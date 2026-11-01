package service_test

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

var syncNow = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)

func yes() *bool { v := true; return &v }

// fakeLister serves a scripted tools/list; err makes the probes fail.
type fakeLister struct {
	tools []mcpx.Tool
	err   error
	calls int
}

func (l *fakeLister) ListTools(context.Context, mcpmodel.Server) ([]mcpx.Tool, error) {
	l.calls++
	return l.tools, l.err
}

// fakeTools is the ToolStore: rows by name for one source, counting every write.
type fakeTools struct {
	rows    map[string]appmodel.ExternalToolRow
	upserts int
}

func (t *fakeTools) ListBySourceWithDetails(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error) {
	out := []appmodel.ExternalToolRow{}
	for _, row := range t.rows {
		if row.SourceID == sourceID {
			out = append(out, row)
		}
	}
	slices.SortFunc(out, func(a, b appmodel.ExternalToolRow) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (t *fakeTools) UpsertExternal(_ context.Context, _ postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error) {
	t.upserts++
	if existing, ok := t.rows[row.Name]; ok {
		// What the SQL does on conflict: the operator choices and the id stay.
		row.ID, row.Policy, row.Public = existing.ID, existing.Policy, existing.Public
	}
	t.rows[row.Name] = row
	return row, nil
}

type syncRig struct {
	svc    mcpservice.MCPSyncService
	f      *fakes
	tools  *fakeTools
	lister *fakeLister
	server mcpmodel.Server
}

func newSyncRig(t *testing.T) *syncRig {
	t.Helper()
	f := &fakes{servers: map[uuid.UUID]mcpmodel.Server{}, vault: map[uuid.UUID]string{}}
	tools := &fakeTools{rows: map[string]appmodel.ExternalToolRow{}}
	lister := &fakeLister{}
	server := mcpmodel.Server{ID: uuid.New(), SourceID: uuid.New(), Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp",
		Transport: mcpx.TransportStreamableHTTP, AuthKind: mcpmodel.AuthNone, Status: mcpmodel.StatusUnknown}
	f.servers[server.ID] = server
	svc := mcpservice.NewMCPSyncService(f, tools, lister, f, f, func() time.Time { return syncNow })
	return &syncRig{svc: svc, f: f, tools: tools, lister: lister, server: server}
}

func (r *syncRig) actions() []string {
	out := []string{}
	for _, e := range r.f.audits {
		out = append(out, e.Action)
	}
	return out
}

func schema(extra string) json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"` + extra + `}}}`)
}

func v1Tools() []mcpx.Tool {
	return []mcpx.Tool{
		{Name: "search_notes", Description: "Search notes", InputSchema: schema(""), Annotations: &mcpx.ToolAnnotations{ReadOnlyHint: yes()}},
		{Name: "delete_note", Description: "Delete a note", InputSchema: schema(""), Annotations: &mcpx.ToolAnnotations{DestructiveHint: yes()}},
		{Name: "add_note", Description: "Add a note", InputSchema: schema("")},
	}
}

func TestRefresh_FirstSyncInsertsWithDefaultPolicies(t *testing.T) {
	r := newSyncRig(t)
	r.lister.tools = v1Tools()

	detail, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)

	require.Equal(t, appmodel.PolicyAuto, r.tools.rows["search_notes"].Policy, "readOnlyHint earns auto")
	require.Equal(t, appmodel.PolicyAsk, r.tools.rows["delete_note"].Policy, "destructive asks")
	require.Equal(t, appmodel.PolicyAsk, r.tools.rows["add_note"].Policy, "no annotations asks")
	for _, row := range r.tools.rows {
		require.False(t, row.Public, "MCP tools are never public (R14)")
		require.False(t, row.NeedsReview)
		require.False(t, row.Missing)
		require.Equal(t, r.server.SourceID, row.SourceID)
	}
	fingerprint, err := mcpx.Fingerprint(v1Tools()[0])
	require.NoError(t, err)
	require.Equal(t, fingerprint, r.tools.rows["search_notes"].Fingerprint)

	require.Equal(t, mcpmodel.StatusOK, r.f.servers[r.server.ID].Status)
	require.Equal(t, syncNow, *r.f.servers[r.server.ID].LastCheckedAt)
	require.Len(t, detail.Tools, 3)
	require.Equal(t, "add_note", detail.Tools[0].Name, "tools come back by name")
	require.Equal(t, "mcp_notes_add_note", detail.Tools[0].ModelName)

	require.Equal(t, []string{"tool.discovered", "tool.discovered", "tool.discovered"}, r.actions())
	var added mcpmodelEvent
	for _, e := range r.f.audits {
		if e.Metadata["tool"] == "add_note" {
			added = mcpmodelEvent{targetType: e.TargetType, targetID: e.TargetID, metadata: e.Metadata}
		}
	}
	require.Equal(t, map[string]any{"serverId": r.server.ID.String(), "tool": "add_note", "fingerprint": r.tools.rows["add_note"].Fingerprint}, added.metadata)
	require.Equal(t, "tool", added.targetType)
	require.Equal(t, r.tools.rows["add_note"].ID.String(), added.targetID)
}

type mcpmodelEvent struct {
	targetType, targetID string
	metadata             map[string]any
}

func TestRefresh_IdenticalSecondSyncWritesNothing(t *testing.T) {
	r := newSyncRig(t)
	r.lister.tools = v1Tools()
	_, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	upserts, audits := r.tools.upserts, len(r.f.audits)

	_, err = r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Equal(t, upserts, r.tools.upserts, "an unchanged list writes no tool row")
	require.Len(t, r.f.audits, audits, "and no audit row")
}

func TestRefresh_ChangedNewAndMissingTools(t *testing.T) {
	r := newSyncRig(t)
	r.lister.tools = v1Tools()
	_, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	// The operator trusted search_notes and switched add_note off before the server changed anything.
	search := r.tools.rows["search_notes"]
	search.Policy = appmodel.PolicyAuto
	r.tools.rows["search_notes"] = search
	add := r.tools.rows["add_note"]
	add.Policy = appmodel.PolicyOff
	r.tools.rows["add_note"] = add
	r.f.audits = nil

	v2 := v1Tools()[:2] // add_note is gone
	v2[0].Description = "Search notes and tags"
	v2 = append(v2, mcpx.Tool{Name: "export_notes", Description: "Export", InputSchema: schema("")})
	r.lister.tools = v2

	_, err = r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)

	changed := r.tools.rows["search_notes"]
	require.True(t, changed.NeedsReview, "a changed definition waits for the operator (R6)")
	require.Equal(t, appmodel.PolicyAuto, changed.Policy, "the policy is not touched")
	require.Equal(t, "Search notes and tags", changed.Description)
	fingerprint, _ := mcpx.Fingerprint(v2[0])
	require.Equal(t, fingerprint, changed.Fingerprint)

	require.False(t, r.tools.rows["delete_note"].NeedsReview, "an unchanged tool stays as it was")
	require.Equal(t, appmodel.PolicyAsk, r.tools.rows["export_notes"].Policy)
	require.False(t, r.tools.rows["export_notes"].NeedsReview)
	gone := r.tools.rows["add_note"]
	require.True(t, gone.Missing)
	require.Equal(t, appmodel.PolicyOff, gone.Policy, "a missing tool keeps the operator choice")

	require.ElementsMatch(t, []string{"tool.changed", "tool.discovered", "tool.missing"}, r.actions())

	// Still missing, still changed: nothing new to report.
	r.f.audits = nil
	_, err = r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Empty(t, r.f.audits)
}

func TestRefresh_ReturningToolIsFoundAgain(t *testing.T) {
	r := newSyncRig(t)
	r.lister.tools = v1Tools()
	_, _ = r.svc.Refresh(orgContext(), r.server.ID)
	r.lister.tools = v1Tools()[:2]
	_, _ = r.svc.Refresh(orgContext(), r.server.ID)
	require.True(t, r.tools.rows["add_note"].Missing)
	r.f.audits = nil

	r.lister.tools = v1Tools()
	_, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	back := r.tools.rows["add_note"]
	require.False(t, back.Missing)
	require.False(t, back.NeedsReview, "same definition as before it vanished")
	require.Equal(t, []string{"tool.discovered"}, r.actions())

	// It comes back different: that is a change as well.
	r.lister.tools = v1Tools()[:2]
	_, _ = r.svc.Refresh(orgContext(), r.server.ID)
	r.f.audits = nil
	altered := v1Tools()
	altered[2].Description = "Add a note (now with side effects)"
	r.lister.tools = altered
	_, err = r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.False(t, r.tools.rows["add_note"].Missing)
	require.True(t, r.tools.rows["add_note"].NeedsReview)
	require.Equal(t, []string{"tool.changed"}, r.actions())
}

func TestRefresh_FailureRecordsStatusAndWritesNoTools(t *testing.T) {
	cases := map[string]struct {
		err    error
		status mcpmodel.Status
		code   errors.Code
	}{
		"unreachable":  {errors.ErrMCPUnavailable, mcpmodel.StatusUnreachable, errors.CodeMCPUnavailable},
		"auth":         {errors.ErrMCPAuthRequired, mcpmodel.StatusAuthRequired, errors.CodeMCPAuthRequired},
		"destination":  {errors.ErrMCPDestinationRejected, mcpmodel.StatusError, errors.CodeMCPDestinationRejected},
		"unclassified": {stderrors.New("boom"), mcpmodel.StatusError, errors.CodeInternalError},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newSyncRig(t)
			r.lister.err = c.err
			_, err := r.svc.Refresh(orgContext(), r.server.ID)
			require.Error(t, err)
			require.Equal(t, c.code, errors.CodeOf(err))
			got := r.f.servers[r.server.ID]
			require.Equal(t, c.status, got.Status)
			require.Equal(t, string(c.code), got.LastErrorCode)
			require.Equal(t, syncNow, *got.LastCheckedAt)
			require.Zero(t, r.tools.upserts)
			require.Empty(t, r.f.audits)
		})
	}
}

func TestRefresh_SuccessClearsAnEarlierError(t *testing.T) {
	r := newSyncRig(t)
	r.lister.err = errors.ErrMCPUnavailable
	_, _ = r.svc.Refresh(orgContext(), r.server.ID)
	r.lister.err = nil
	_, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Equal(t, mcpmodel.StatusOK, r.f.servers[r.server.ID].Status)
	require.Empty(t, r.f.servers[r.server.ID].LastErrorCode)
}

func TestTest_ProbesWithoutTouchingToolsOrAudit(t *testing.T) {
	r := newSyncRig(t)
	r.lister.tools = v1Tools()
	result, err := r.svc.Test(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Equal(t, mcpmodel.TestResult{OK: true, ToolCount: 3}, result)
	require.Zero(t, r.tools.upserts)
	require.Empty(t, r.f.audits)
	require.Equal(t, mcpmodel.StatusOK, r.f.servers[r.server.ID].Status)
	require.Equal(t, syncNow, *r.f.servers[r.server.ID].LastCheckedAt)

	r.lister.err = errors.ErrMCPAuthRequired
	result, err = r.svc.Test(orgContext(), r.server.ID)
	require.NoError(t, err, "a failed probe is an answer, not an HTTP error")
	require.Equal(t, mcpmodel.TestResult{OK: false, ErrorCode: string(errors.CodeMCPAuthRequired)}, result)
	require.Equal(t, mcpmodel.StatusAuthRequired, r.f.servers[r.server.ID].Status)
}

func TestSync_UnknownServerIsNotFoundAndNeverDials(t *testing.T) {
	r := newSyncRig(t)
	other := uuid.New()
	_, err := r.svc.Test(orgContext(), other)
	requireCode(t, err, errors.CodeMCPServerNotFound)
	_, err = r.svc.Refresh(orgContext(), other)
	requireCode(t, err, errors.CodeMCPServerNotFound)
	_, err = r.svc.Detail(orgContext(), other)
	requireCode(t, err, errors.CodeMCPServerNotFound)
	require.Zero(t, r.lister.calls)
}

func TestDetail_ListsStoredToolsWithModelNames(t *testing.T) {
	r := newSyncRig(t)
	r.lister.tools = []mcpx.Tool{{Name: "Get-Note", InputSchema: schema("")}, {Name: "get_note", InputSchema: schema("")}}
	_, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.NoError(t, err)
	detail, err := r.svc.Detail(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Len(t, detail.Tools, 2)
	require.NotEqual(t, detail.Tools[0].ModelName, detail.Tools[1].ModelName, "two tools never share a model name")
	require.Equal(t, "notes", detail.Slug)
}
