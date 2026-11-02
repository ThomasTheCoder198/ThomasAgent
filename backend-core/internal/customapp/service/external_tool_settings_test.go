package service_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	externalSlug = "notes"
	externalName = "search_notes"
)

// seedExternal stores an MCP tool the way a sync leaves it: policy `auto`, optionally waiting for review.
func (h *harness) seedExternal(needsReview bool) appmodel.ExternalToolRow {
	tool := appmodel.Tool{ID: uuid.New(), SourceID: uuid.New(), Name: externalName, Policy: appmodel.PolicyAuto,
		Fingerprint: "fp1", Kind: appmodel.SourceKindMCP, NeedsReview: needsReview}
	row := appmodel.ExternalToolRow{Tool: tool, Description: "Search the notes", ServerID: uuid.New(), ServerSlug: externalSlug}
	h.repo.tools[tool.ID] = tool
	h.repo.external[tool.ID] = row
	return row
}

func TestUpdateTool_ReviewedClearsNeedsReviewAndAudits(t *testing.T) {
	h := newHarness(t)
	row := h.seedExternal(true)
	reviewed := true

	got, err := h.svc.UpdateTool(h.ctx(), row.ID, appmodel.ToolUpdate{Reviewed: &reviewed})
	require.NoError(t, err)
	require.False(t, got.NeedsReview)
	require.Equal(t, appmodel.PolicyAuto, got.Policy, "reviewing does not touch the policy")
	require.Equal(t, "mcp_notes_search_notes", got.ModelName)
	require.NotNil(t, got.External)
	require.False(t, h.repo.tools[row.ID].NeedsReview)

	require.Equal(t, []string{"tool.reviewed"}, h.auditActions())
	event := h.audit.events[0]
	require.Equal(t, "tool", event.TargetType)
	require.Equal(t, row.ID.String(), event.TargetID)
	require.Equal(t, map[string]any{"toolId": row.ID.String(), "via": "reviewed"}, event.Metadata)

	_, err = h.svc.UpdateTool(h.ctx(), row.ID, appmodel.ToolUpdate{Reviewed: &reviewed})
	require.NoError(t, err)
	require.Equal(t, []string{"tool.reviewed"}, h.auditActions(), "a tool that is not waiting has nothing to review")
}

func TestUpdateTool_AnyPolicyPatchClearsNeedsReview(t *testing.T) {
	h := newHarness(t)
	row := h.seedExternal(true)
	same := appmodel.PolicyAuto

	got, err := h.svc.UpdateTool(h.ctx(), row.ID, appmodel.ToolUpdate{Policy: &same})
	require.NoError(t, err)
	require.False(t, got.NeedsReview)
	require.Equal(t, []string{"tool.reviewed"}, h.auditActions(), "the same policy changes nothing but still confirms the tool")
	require.Equal(t, "policy", h.audit.events[0].Metadata["via"])

	again := h.seedExternal(true)
	off := appmodel.PolicyOff
	_, err = h.svc.UpdateTool(h.ctx(), again.ID, appmodel.ToolUpdate{Policy: &off})
	require.NoError(t, err)
	require.Equal(t, []string{"tool.reviewed", "tool.policy.changed", "tool.reviewed"}, h.auditActions())
	require.Equal(t, appmodel.PolicyOff, h.repo.tools[again.ID].Policy)
}

func TestUpdateTool_PublicIsNotSupportedForExternalTools(t *testing.T) {
	h := newHarness(t)
	row := h.seedExternal(false)
	public := true
	_, err := h.svc.UpdateTool(h.ctx(), row.ID, appmodel.ToolUpdate{Public: &public})
	require.Equal(t, errors.FieldCodeNotSupportedForSource, fieldCode(t, err, "public"))

	private := false
	_, err = h.svc.UpdateTool(h.ctx(), row.ID, appmodel.ToolUpdate{Public: &private})
	require.NoError(t, err, "public=false is always allowed")
	require.Empty(t, h.auditActions())
}

func TestUpdateTool_ReviewedFalseAndAppToolsAreRefused(t *testing.T) {
	h := newHarness(t)
	row := h.seedExternal(true)
	no := false
	_, err := h.svc.UpdateTool(h.ctx(), row.ID, appmodel.ToolUpdate{Reviewed: &no})
	require.Equal(t, errors.FieldCodeInvalid, fieldCode(t, err, "reviewed"))

	app := upload(h, manifestV("1.0.0", ""), false)
	yes := true
	_, err = h.svc.UpdateTool(h.ctx(), app.App.Tools[0].ID, appmodel.ToolUpdate{Reviewed: &yes})
	require.Equal(t, errors.FieldCodeNotSupportedForSource, fieldCode(t, err, "reviewed"), "an App tool has nothing to review")
}

func TestUpdateTool_ReviewedAloneIsABody(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.UpdateTool(h.ctx(), uuid.New(), appmodel.ToolUpdate{})
	require.Equal(t, errors.FieldCodeRequired, fieldCode(t, err, "body"))
}

// A Composio meta tool is named verbatim (R3): the operator's view must show the name the model sees, not an mcp_ one.
func TestUpdateTool_ComposioToolViewKeepsComposiosName(t *testing.T) {
	h := newHarness(t)
	tool := appmodel.Tool{ID: uuid.New(), SourceID: uuid.New(), Name: "COMPOSIO_SEARCH_TOOLS", Policy: appmodel.PolicyAuto,
		Fingerprint: "fp1", Kind: appmodel.SourceKindComposio, NeedsReview: true}
	h.repo.tools[tool.ID] = tool
	h.repo.external[tool.ID] = appmodel.ExternalToolRow{Tool: tool, Description: "Discovery"}
	reviewed := true

	got, err := h.svc.UpdateTool(h.ctx(), tool.ID, appmodel.ToolUpdate{Reviewed: &reviewed})

	require.NoError(t, err)
	require.Equal(t, "COMPOSIO_SEARCH_TOOLS", got.ModelName)
}
