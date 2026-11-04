package service_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

// manifestWithToolsVersion is an app with n tools t0..t(n-1): not readOnly, so their policy starts at ask.
func manifestWithToolsVersion(slug string, n int, version string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "schemaVersion: 1\nid: %s\nname: %s\nversion: %s\nservice: {baseUrl: \"https://%s.example.com/api\"}\ntools:\n", slug, slug, version, slug)
	for i := range n {
		fmt.Fprintf(&b, `  - name: t%d
    description: Tool %d
    route: /tools/t%d
    inputSchema:
      type: object
      additionalProperties: false
      properties: {q: {type: string, maxLength: 80}}
`, i, i, i)
	}
	return b.String()
}

func manifestWithTools(slug string, n int) string { return manifestWithToolsVersion(slug, n, "1.0.0") }

// fieldCode is the code reported for field in a VALIDATION_FAILED error.
func fieldCode(t *testing.T, err error, field string) string {
	t.Helper()
	app := errors.ToAppError(err)
	require.Equal(t, errors.CodeValidationFailed, app.Code, "error: %v", err)
	for _, f := range app.Details["fields"].([]map[string]string) { // the shape errors.FieldError builds
		if f["field"] == field {
			return f["code"]
		}
	}
	require.Failf(t, "field not reported", "%s in %v", field, app.Details)
	return ""
}

func TestUpdateTool_PolicyAndPublicRules(t *testing.T) {
	h := newHarness(t)
	app, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})
	toolID := app.App.Tools[0].ID

	off := appmodel.PolicyOff
	got, err := h.svc.UpdateTool(h.ctx(), toolID, appmodel.ToolUpdate{Policy: &off})
	require.NoError(t, err)
	require.Equal(t, appmodel.PolicyOff, got.Policy)

	public := true
	_, err = h.svc.UpdateTool(h.ctx(), toolID, appmodel.ToolUpdate{Public: &public})
	require.Equal(t, errors.FieldCodeNotPublicInManifest, fieldCode(t, err, "public"))

	bad := appmodel.Policy("sometimes")
	_, err = h.svc.UpdateTool(h.ctx(), toolID, appmodel.ToolUpdate{Policy: &bad})
	require.Equal(t, errors.FieldCodeInvalid, fieldCode(t, err, "policy"))

	_, err = h.svc.UpdateTool(h.ctx(), h.randomID(), appmodel.ToolUpdate{Policy: &off})
	require.ErrorIs(t, err, errors.ErrToolNotFound)
	require.Contains(t, h.auditActions(), "tool.policy.changed")
}

func TestUpdateTool_PublicAllowedWhenManifestPublic(t *testing.T) {
	h := newHarness(t)
	app, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", "public: true"))})
	public := true
	got, err := h.svc.UpdateTool(h.ctx(), app.App.Tools[0].ID, appmodel.ToolUpdate{Public: &public})
	require.NoError(t, err)
	require.True(t, got.Public)
}

func TestSetAgentSources_ValidatesOwnershipAndToolCap(t *testing.T) {
	h := newHarness(t, withMaxTools(testTightMaxTools))                                                  // MaxTools = 6 for this test; the KB contributes 4
	small, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})    // 1 tool
	big, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestWithTools("big", 2))}) // 2 tools
	agent := h.agent("org-a")

	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{small.App.SourceID}))
	err := h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{small.App.SourceID, big.App.SourceID})
	require.Equal(t, errors.FieldCodeTooManyTools, fieldCode(t, err, "sourceIds"), "4 KB + 1 + 2 > 6")

	err = h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{h.foreignSource("org-b")})
	require.Equal(t, errors.FieldCodeInvalid, fieldCode(t, err, "sourceIds"))
	_, err = h.svc.AgentSources(h.ctx(), h.randomID())
	require.ErrorIs(t, err, errors.ErrAgentNotFound)
}

func TestOfferedTools_OnlyEnabledActiveNonOff(t *testing.T) {
	h := newHarness(t)
	a, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestWithTools("alpha", 3))})
	agent := h.agent("org-a")
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{a.App.SourceID}))
	off := appmodel.PolicyOff
	_, _ = h.svc.UpdateTool(h.ctx(), a.App.Tools[1].ID, appmodel.ToolUpdate{Policy: &off})
	// v2 drops the third tool: its row stays, but it is not offered (R16).
	_, _ = h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestWithToolsVersion("alpha", 2, "2.0.0")), Activate: true})

	offered, err := h.svc.OfferedTools(h.ctx(), agent)
	require.NoError(t, err)
	require.Len(t, offered, 1)
	require.Equal(t, "t0", offered[0].Tool.Name)
	require.Equal(t, "2.0.0", offered[0].AppVersion)
	require.Equal(t, "alpha", offered[0].AppSlug)

	other, err := h.svc.OfferedTools(h.ctx(), h.agent("org-a"))
	require.NoError(t, err)
	require.Empty(t, other, "an App is enabled for no Agent by default (R17)")
}

// apps.deleted_at is a soft delete: nothing cascades, so every offer/enable/change path filters live apps (index "Soft delete").
func TestDeletedApp_OffersNothingAndCannotBeEnabled(t *testing.T) {
	h := newHarness(t)
	a, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestWithTools("alpha", 1))})
	agent := h.agent("org-a")
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{a.App.SourceID}))
	require.NoError(t, h.svc.Delete(h.ctx(), a.App.ID))

	offered, err := h.svc.OfferedTools(h.ctx(), agent)
	require.NoError(t, err)
	require.Empty(t, offered, "SoftDelete removes the source's agent_tool_sources rows (3a.1-4) and OfferedTools filters live apps")

	err = h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{a.App.SourceID})
	require.ErrorIs(t, err, errors.ErrAppNotFound)

	off := appmodel.PolicyOff
	_, err = h.svc.UpdateTool(h.ctx(), a.App.Tools[0].ID, appmodel.ToolUpdate{Policy: &off})
	require.ErrorIs(t, err, errors.ErrToolNotFound)
}

func TestUpdateTool_NeedsAFieldAndNoChangeWritesNoAudit(t *testing.T) {
	h := newHarness(t)
	app := upload(h, manifestV("1.0.0", ""), false)
	toolID := app.App.Tools[0].ID

	_, err := h.svc.UpdateTool(h.ctx(), toolID, appmodel.ToolUpdate{})
	require.Equal(t, errors.FieldCodeRequired, fieldCode(t, err, "body"))

	before := len(h.audit.events)
	same := app.App.Tools[0].Policy
	got, err := h.svc.UpdateTool(h.ctx(), toolID, appmodel.ToolUpdate{Policy: &same})
	require.NoError(t, err)
	require.Equal(t, same, got.Policy)
	require.Len(t, h.audit.events, before, "setting what is already set is not a change")
}

func TestUpdateTool_AuditsFromToWithTheOperatorReason(t *testing.T) {
	h := newHarness(t)
	app := upload(h, manifestV("1.0.0", "public: true"), false)
	tool := app.App.Tools[0]
	off, public := appmodel.PolicyOff, true
	_, err := h.svc.UpdateTool(h.ctx(), tool.ID, appmodel.ToolUpdate{Policy: &off, Public: &public})
	require.NoError(t, err)

	events := h.audit.events[len(h.audit.events)-2:]
	require.Equal(t, "tool.policy.changed", events[0].Action)
	require.Equal(t, "tool", events[0].TargetType)
	require.Equal(t, tool.ID.String(), events[0].TargetID)
	require.Equal(t, map[string]any{"toolId": tool.ID.String(), "from": "ask", "to": "off", "reason": "operator"}, events[0].Metadata)
	require.Equal(t, "tool.public.changed", events[1].Action)
	require.Equal(t, map[string]any{"toolId": tool.ID.String(), "from": false, "to": true, "reason": "operator"}, events[1].Metadata)
}

func TestSetAgentSources_ReplacesDedupesAuditsAndReports(t *testing.T) {
	h := newHarness(t)
	a := upload(h, manifestWithTools("alpha", 2), false)
	b := upload(h, manifestWithTools("beta", 1), false)
	agent := h.agent("org-a")

	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{a.App.SourceID, a.App.SourceID}))
	got, err := h.svc.AgentSources(h.ctx(), agent)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{a.App.SourceID}, got.SourceIDs, "a repeated id is one source")
	require.Equal(t, testKBTools+2, got.ToolCount)
	require.Equal(t, testMaxTools, got.MaxTools)

	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{b.App.SourceID}))
	got, _ = h.svc.AgentSources(h.ctx(), agent)
	require.Equal(t, []uuid.UUID{b.App.SourceID}, got.SourceIDs, "PUT replaces, never merges")

	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, nil))
	got, _ = h.svc.AgentSources(h.ctx(), agent)
	require.Empty(t, got.SourceIDs)
	require.Equal(t, testKBTools, got.ToolCount)

	last := h.audit.events[len(h.audit.events)-1]
	require.Equal(t, "agent.tool_sources.changed", last.Action)
	require.Equal(t, agent.String(), last.Metadata["agentId"])
}

func TestAgentSources_KBToolCountIsReadOnEveryCall(t *testing.T) {
	kb := testKBTools
	h := newHarness(t, withKBToolCount(func() int { return kb }))
	a := upload(h, manifestWithTools("alpha", 2), false)
	agent := h.agent("org-a")
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), agent, []uuid.UUID{a.App.SourceID}))

	got, err := h.svc.AgentSources(h.ctx(), agent)
	require.NoError(t, err)
	require.Equal(t, testKBTools+2, got.ToolCount)

	kb = testKBTools + 1 // ragx's manifest changed after the service was built
	got, err = h.svc.AgentSources(h.ctx(), agent)
	require.NoError(t, err)
	require.Equal(t, testKBTools+3, got.ToolCount)
}

func TestSetAgentSources_AnotherOrgsAgentIsNotFound(t *testing.T) {
	h := newHarness(t)
	a := upload(h, manifestWithTools("alpha", 1), false)
	err := h.svc.SetAgentSources(h.ctx(), h.agent("org-b"), []uuid.UUID{a.App.SourceID})
	require.ErrorIs(t, err, errors.ErrAgentNotFound)
}

func TestSetAgentSources_OffToolsDoNotCountTowardTheCap(t *testing.T) {
	h := newHarness(t, withMaxTools(testTightMaxTools))
	a := upload(h, manifestWithTools("alpha", 3), false)
	off := appmodel.PolicyOff
	for _, tool := range a.App.Tools[:2] {
		_, err := h.svc.UpdateTool(h.ctx(), tool.ID, appmodel.ToolUpdate{Policy: &off})
		require.NoError(t, err)
	}
	require.NoError(t, h.svc.SetAgentSources(h.ctx(), h.agent("org-a"), []uuid.UUID{a.App.SourceID}), "4 KB + 1 offered <= 6")
}

func TestListToolCalls_PagesNewestFirst(t *testing.T) {
	h := newHarness(t)
	base := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	for i := range 5 { // newest first, as the repository returns them
		h.repo.calls = append(h.repo.calls, appmodel.ToolCallRow{ID: uuid.New(), At: base.Add(-time.Duration(i) * time.Minute), Tool: fmt.Sprintf("c%d", i)})
	}

	first, err := h.svc.ListToolCalls(h.ctx(), appmodel.ToolCallQuery{Params: pagination.Params{Limit: testCallsPageLimit}})
	require.NoError(t, err)
	require.Len(t, first.Items, testCallsPageLimit)
	require.NotEmpty(t, first.NextCursor)

	second, err := h.svc.ListToolCalls(h.ctx(), appmodel.ToolCallQuery{Params: pagination.Params{Cursor: first.NextCursor, Limit: testCallsPageMax}})
	require.NoError(t, err)
	require.Equal(t, []string{"c2", "c3", "c4"}, []string{second.Items[0].Tool, second.Items[1].Tool, second.Items[2].Tool})
	require.Empty(t, second.NextCursor, "the last page has no cursor")

	_, err = h.svc.ListToolCalls(h.ctx(), appmodel.ToolCallQuery{Params: pagination.Params{Cursor: "not-a-cursor", Limit: 1}})
	require.Equal(t, errors.FieldCodeInvalid, fieldCode(t, err, "cursor"))
}
