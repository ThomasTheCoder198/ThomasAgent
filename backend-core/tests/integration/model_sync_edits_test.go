package integration

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

func refOf[T any](value T) *T { return &value }

func modelByRef(t *testing.T, router http.Handler, ref string) map[string]any {
	t.Helper()
	for _, item := range listOf(t, send(router, http.MethodGet, "/api/v1/models", "", nil)) {
		entry := item.(map[string]any)
		if entry["modelRef"] == ref {
			return entry
		}
	}
	t.Fatalf("model %s not listed", ref)
	return nil
}

func TestModels_OperatorEditsSurviveSyncPerFieldAndCanBeReset(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	syncPath := "/api/v1/providers/" + provider.ID.String() + "/sync"
	chat := []llmmodel.Capability{llmmodel.CapabilityChat}
	fixture.catalog.models = []llmmodel.RemoteModel{{ModelRef: "x/synced", DisplayName: "Remote", Capabilities: chat,
		ContextWindow: refOf(8000), InputPricePerMTok: refOf(1.0), OutputPricePerMTok: refOf(2.0)}}
	require.Equal(t, http.StatusOK, send(router, http.MethodPost, syncPath, "", nil).Code)
	synced := modelByRef(t, router, "x/synced")
	id := synced["id"].(string)
	path := "/api/v1/models/" + id
	require.Equal(t, []any{}, synced["editedFields"])

	// Saving a value that equals the stored one is not an edit.
	res := send(router, http.MethodPatch, path, `{"displayName":"Remote","contextWindow":8000}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, []any{}, dataOf(t, res)["editedFields"])

	res = send(router, http.MethodPatch, path, `{"displayName":"Mine","contextWindow":9000,"inputPricePerMTok":0.5}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, []any{"contextWindow", "displayName", "inputPricePerMTok"}, dataOf(t, res)["editedFields"])

	fixture.catalog.models = []llmmodel.RemoteModel{
		{ModelRef: "x/synced", DisplayName: "Remote v2", Capabilities: chat, ContextWindow: refOf(16000), InputPricePerMTok: refOf(3.0), OutputPricePerMTok: refOf(4.0)},
		{ModelRef: "x/new", DisplayName: "New", Capabilities: chat},
	}
	require.Equal(t, http.StatusOK, send(router, http.MethodPost, syncPath, "", nil).Code)
	after := modelByRef(t, router, "x/synced")
	require.Equal(t, "Mine", after["displayName"])
	require.EqualValues(t, 9000, after["contextWindow"])
	require.EqualValues(t, 0.5, after["inputPricePerMTok"])
	require.EqualValues(t, 4.0, after["outputPricePerMTok"], "an unedited field follows the provider")
	provided := after["providerValues"].(map[string]any)
	require.Equal(t, "Remote v2", provided["displayName"])
	require.EqualValues(t, 16000, provided["contextWindow"])
	require.EqualValues(t, 3.0, provided["inputPricePerMTok"])
	require.Equal(t, "New", modelByRef(t, router, "x/new")["displayName"], "new remote models are still added")

	res = send(router, http.MethodPost, path+"/reset", `{"fields":["displayName","inputPricePerMTok"]}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	reset := dataOf(t, res)
	require.Equal(t, "Remote v2", reset["displayName"])
	require.EqualValues(t, 3.0, reset["inputPricePerMTok"])
	require.EqualValues(t, 9000, reset["contextWindow"], "an unlisted field keeps the edit")
	require.Equal(t, []any{"contextWindow"}, reset["editedFields"])

	// Removed remote models are still pruned; a model absent from the catalog and unused goes away.
	fixture.catalog.models = []llmmodel.RemoteModel{{ModelRef: "x/synced", DisplayName: "Remote v2", Capabilities: chat}}
	require.Equal(t, http.StatusOK, send(router, http.MethodPost, syncPath, "", nil).Code)
	require.Len(t, listOf(t, send(router, http.MethodGet, "/api/v1/models", "", nil)), 1)
}

func TestModels_ResetIsRefusedForManualModelsAndUnknownFields(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	manual := seedChatModel(t, fixture, provider, "x/manual", llmmodel.CapabilityChat)
	res := send(router, http.MethodPost, "/api/v1/models/"+manual.String()+"/reset", `{"fields":["displayName"]}`, nil)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())

	syncPath := "/api/v1/providers/" + provider.ID.String() + "/sync"
	fixture.catalog.models = []llmmodel.RemoteModel{{ModelRef: "x/synced", DisplayName: "R", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}}}
	require.Equal(t, http.StatusOK, send(router, http.MethodPost, syncPath, "", nil).Code)
	path := "/api/v1/models/" + modelByRef(t, router, "x/synced")["id"].(string) + "/reset"
	require.Equal(t, http.StatusBadRequest, send(router, http.MethodPost, path, `{"fields":["telepathy"]}`, nil).Code)
	require.Equal(t, http.StatusBadRequest, send(router, http.MethodPost, path, `{"fields":[]}`, nil).Code)
}

func TestProviders_TestAndSyncNameAnUnreachableHost(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	fixture.catalog.err = errors.ErrLLMProviderUnreachable
	for _, action := range []string{"test", "sync"} {
		res := send(router, http.MethodPost, "/api/v1/providers/"+provider.ID.String()+"/"+action, "", nil)
		require.Equal(t, http.StatusBadGateway, res.Code, action)
		require.Equal(t, "LLM_PROVIDER_UNREACHABLE", errorOf(t, res)["code"], action)
	}
	fixture.catalog.err = errors.ErrProviderUnavailable
	res := send(router, http.MethodPost, "/api/v1/providers/"+provider.ID.String()+"/test", "", nil)
	require.Equal(t, "PROVIDER_UNAVAILABLE", errorOf(t, res)["code"], "the same endpoint now reports an outage by code")
}
