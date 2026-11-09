package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

func TestModels_PatchEditsDisplayNameMetadataAndKeepsAbsentFields(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	id := seedChatModel(t, fixture, provider, "x/edit", llmmodel.CapabilityChat)
	path := "/api/v1/models/" + id.String()

	res := send(router, http.MethodPatch, path,
		`{"displayName":"  Edited ","contextWindow":64000,"inputPricePerMTok":1.5,"outputPricePerMTok":0}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	got := dataOf(t, res)
	require.Equal(t, "Edited", got["displayName"])
	require.EqualValues(t, 64000, got["contextWindow"])
	require.EqualValues(t, 1.5, got["inputPricePerMTok"])
	require.EqualValues(t, 0, got["outputPricePerMTok"])
	require.Equal(t, []any{"chat"}, got["capabilities"], "absent capabilities stay")
	require.Equal(t, false, got["capabilitiesEdited"], "a metadata edit is not a capability edit")

	res = send(router, http.MethodPatch, path, `{"contextWindow":null}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	got = dataOf(t, res)
	require.NotContains(t, got, "contextWindow", "null clears")
	require.EqualValues(t, 1.5, got["inputPricePerMTok"], "absent price stays")

	require.Equal(t, http.StatusBadRequest, send(router, http.MethodPatch, path, `{"contextWindow":0}`, nil).Code)
	require.Equal(t, http.StatusBadRequest, send(router, http.MethodPatch, path, `{"outputPricePerMTok":-1}`, nil).Code)
	require.Equal(t, http.StatusBadRequest, send(router, http.MethodPatch, path, `{}`, nil).Code, "an empty edit names nothing")
}

func TestModels_DeleteRefusesAssignedRolesAndAgentOverrides(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	free := seedChatModel(t, fixture, provider, "x/free", llmmodel.CapabilityChat)
	roleModel := seedChatModel(t, fixture, provider, "x/role", llmmodel.CapabilityChat, llmmodel.CapabilityTools)
	pinned := seedChatModel(t, fixture, provider, "x/pinned", llmmodel.CapabilityChat)
	require.NoError(t, fixture.roles.AssignRole(platformContext(context.Background()), llmmodel.RoleChatDefault, roleModel))
	seedReadyOrg(t, fixture.pool, "org-pin")
	overrides, err := json.Marshal(map[string]string{"chat.fast": pinned.String()})
	require.NoError(t, err)
	_, err = fixture.pool.Exec(context.Background(), `INSERT INTO agents (id, tenant_id, name, kb_id, model_overrides) VALUES ($1,'org-pin','A',$2,$3)`,
		uuid.New(), uuid.New(), overrides)
	require.NoError(t, err)

	for _, id := range []uuid.UUID{roleModel, pinned} {
		res := send(router, http.MethodDelete, "/api/v1/models/"+id.String(), "", nil)
		require.Equal(t, http.StatusConflict, res.Code)
		require.Equal(t, "LLM_MODEL_IN_USE", errorOf(t, res)["code"])
	}
	require.Equal(t, http.StatusOK, send(router, http.MethodDelete, "/api/v1/models/"+free.String(), "", nil).Code)
	require.Equal(t, http.StatusNotFound, send(router, http.MethodDelete, "/api/v1/models/"+free.String(), "", nil).Code)
}
