package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	composiodto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/dto"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

func TestSettingsResponse_ToolsFollowTheContractShape(t *testing.T) {
	source := uuid.New()
	row := appmodel.ExternalToolRow{Tool: appmodel.Tool{ID: uuid.New(), SourceID: source, Name: "COMPOSIO_MULTI_EXECUTE_TOOL", Policy: appmodel.PolicyAsk,
		Kind: appmodel.SourceKindComposio, NeedsReview: true}, Description: "Runs app actions", Annotations: json.RawMessage(`{"readOnlyHint":false}`)}
	settings := composiomodel.Settings{Configured: true, HasKey: true, Toolkits: []string{"github"}, Status: composiomodel.StatusOK, SourceID: &source,
		Tools: []appmodel.ToolView{{Tool: row.Tool, ModelName: row.Name, External: &row}}}

	raw, err := json.Marshal(composiodto.NewSettingsResponse(settings))
	require.NoError(t, err)

	var got struct {
		Tools []map[string]any `json:"tools"`
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	require.Len(t, got.Tools, 1)
	tool := got.Tools[0]
	require.Equal(t, "COMPOSIO_MULTI_EXECUTE_TOOL", tool["name"])
	require.Equal(t, "COMPOSIO_MULTI_EXECUTE_TOOL", tool["modelName"])
	require.Equal(t, "Runs app actions", tool["description"])
	require.Equal(t, "ask", tool["policy"])
	require.Equal(t, "composio", tool["source"])
	require.Equal(t, true, tool["needsReview"])
	require.Equal(t, true, tool["inActiveVersion"])
	require.Equal(t, "skip", tool["failureMode"])
}

func TestSettingsResponse_NoToolsIsAnEmptyArrayNotNull(t *testing.T) {
	raw, err := json.Marshal(composiodto.NewSettingsResponse(composiomodel.EmptySettings()))
	require.NoError(t, err)
	require.Contains(t, string(raw), `"tools":[]`)
}

func TestAccountResponses_CarryOnlyToolkitStatusAndCreatedAt(t *testing.T) {
	created := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

	raw, err := json.Marshal(composiodto.NewAccountResponses([]composiomodel.Account{{Toolkit: "github", Status: "ACTIVE", CreatedAt: created}}))
	require.NoError(t, err)

	require.JSONEq(t, `[{"toolkit":"github","status":"ACTIVE","createdAt":"2026-11-03T09:00:00Z"}]`, string(raw))
	empty, err := json.Marshal(composiodto.NewAccountResponses(nil))
	require.NoError(t, err)
	require.Equal(t, "[]", string(empty))
}
