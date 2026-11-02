package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

var metaToolNames = []string{composiomodel.ToolGetToolSchemas, composiomodel.ToolManageConnection, composiomodel.ToolMultiExecute,
	composiomodel.ToolRemoteBash, composiomodel.ToolRemoteWorkbench, composiomodel.ToolSearchTools}

func yes() *bool { v := true; return &v }

func metaTools() []mcpx.Tool {
	tools := make([]mcpx.Tool, 0, len(metaToolNames))
	for _, name := range metaToolNames {
		tool := mcpx.Tool{Name: name, Description: "d " + name, InputSchema: json.RawMessage(`{"type":"object"}`)}
		if name == composiomodel.ToolSearchTools || name == composiomodel.ToolGetToolSchemas {
			tool.Annotations = &mcpx.ToolAnnotations{ReadOnlyHint: yes()}
		}
		tools = append(tools, tool)
	}
	return tools
}

// fakeTools is the shared tools table: rows by (source, name).
type fakeTools struct {
	rows map[string]appmodel.ExternalToolRow
}

func rowKey(sourceID uuid.UUID, name string) string { return sourceID.String() + "/" + name }

func (f *fakeTools) ListBySourceWithDetails(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error) {
	var out []appmodel.ExternalToolRow
	for _, row := range f.rows {
		if row.SourceID == sourceID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (f *fakeTools) UpsertExternal(_ context.Context, _ postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error) {
	if existing, ok := f.rows[rowKey(row.SourceID, row.Name)]; ok {
		row.ID, row.Policy, row.Public = existing.ID, existing.Policy, existing.Public
	}
	f.rows[rowKey(row.SourceID, row.Name)] = row
	return row, nil
}

func (f *fakeTools) byName(name string) appmodel.ExternalToolRow {
	for _, row := range f.rows {
		if row.Name == name {
			return row
		}
	}
	return appmodel.ExternalToolRow{}
}

// fakeLister answers each dial with the next scripted result (the last one repeats) and keeps the endpoints it got.
type fakeLister struct {
	script    []listResult
	endpoints []mcpx.Endpoint
}

type listResult struct {
	tools []mcpx.Tool
	err   error
}

func (l *fakeLister) ListTools(_ context.Context, endpoint mcpx.Endpoint) ([]mcpx.Tool, error) {
	l.endpoints = append(l.endpoints, endpoint)
	result := l.script[0]
	if len(l.script) > 1 {
		l.script = l.script[1:]
	}
	return result.tools, result.err
}

func syncFixture(t *testing.T, script ...listResult) (composioservice.ComposioService, *world, *fakeTools, *fakeLister) {
	t.Helper()
	w := newWorld()
	tools := &fakeTools{rows: map[string]appmodel.ExternalToolRow{}}
	lister := &fakeLister{script: script}
	svc := composioservice.NewComposioService(fakeRepo{w}, fakeSources{w}, fakeSecrets{w}, fakeClient{w}, fakeTx{}, fakeAudit{w}, 3, nil,
		composioservice.WithSync(tools, lister, func() time.Time { return time.Unix(0, 0) }))
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)
	w.audit = nil
	return svc, w, tools, lister
}

func auditActions(w *world) []string {
	var actions []string
	for _, e := range w.audit {
		actions = append(actions, e.Action)
	}
	return actions
}

func TestRefresh_InsertsTheSixMetaToolsWithTheOD2Policies(t *testing.T) {
	svc, w, tools, lister := syncFixture(t, listResult{tools: metaTools()})

	result, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, composiomodel.SyncResult{Listed: 6, Discovered: 6}, result)
	want := map[string]appmodel.Policy{
		composiomodel.ToolSearchTools: appmodel.PolicyAuto, composiomodel.ToolGetToolSchemas: appmodel.PolicyAuto,
		composiomodel.ToolManageConnection: appmodel.PolicyAuto, composiomodel.ToolMultiExecute: appmodel.PolicyAsk,
		composiomodel.ToolRemoteBash: appmodel.PolicyOff, composiomodel.ToolRemoteWorkbench: appmodel.PolicyOff,
	}
	for name, policy := range want {
		row := tools.byName(name)
		require.Equal(t, policy, row.Policy, name)
		require.False(t, row.NeedsReview, name)
		require.False(t, row.Public, name)
		require.Equal(t, w.connections[tenantA].SourceID, row.SourceID)
	}
	require.Len(t, w.audit, 6)
	for _, e := range w.audit {
		require.Equal(t, "tool.discovered", e.Action)
		require.Equal(t, "composio", e.Metadata["source"])
		require.NotContains(t, e.Metadata, "description")
	}
	require.Equal(t, composiomodel.StatusOK, w.connections[tenantA].Status)

	require.Len(t, lister.endpoints, 1)
	endpoint := lister.endpoints[0]
	require.Equal(t, mcpx.TransportStreamableHTTP, endpoint.Transport)
	require.Equal(t, w.connections[tenantA].MCPURL, endpoint.URL)
	headers, err := endpoint.Headers(context.Background())
	require.NoError(t, err)
	require.Equal(t, keyOne, headers.Get("x-api-key"))
}

func TestRefresh_AnUnchangedListWritesNothing(t *testing.T) {
	svc, w, _, _ := syncFixture(t, listResult{tools: metaTools()})
	_, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)
	w.audit = nil

	result, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, composiomodel.SyncResult{Listed: 6}, result)
	require.Empty(t, w.audit)
}

func TestRefresh_ChangedToolNeedsReviewKeepsPolicyAndMissingToolIsFlagged(t *testing.T) {
	changed := metaTools()
	changed[0].Description = "a rug pull" // COMPOSIO_GET_TOOL_SCHEMAS
	svc, w, tools, _ := syncFixture(t, listResult{tools: metaTools()}, listResult{tools: changed[:5]})
	_, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)
	source := w.connections[tenantA].SourceID
	operatorChoice := tools.byName(composiomodel.ToolMultiExecute)
	operatorChoice.Policy = appmodel.PolicyAuto
	tools.rows[rowKey(source, composiomodel.ToolMultiExecute)] = operatorChoice
	w.audit = nil

	result, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, composiomodel.SyncResult{Listed: 5, Changed: 1, Missing: 1}, result)
	row := tools.byName(composiomodel.ToolGetToolSchemas)
	require.True(t, row.NeedsReview)
	require.Equal(t, appmodel.PolicyAuto, row.Policy)
	require.True(t, tools.byName(composiomodel.ToolSearchTools).Missing, "the last tool of the old list is gone")
	require.Equal(t, appmodel.PolicyAuto, tools.byName(composiomodel.ToolMultiExecute).Policy, "the operator's policy survives a sync")
	require.ElementsMatch(t, []string{"tool.changed", "tool.missing"}, auditActions(w))
}

func TestRefresh_DropsNamesTheProviderWouldRefuse(t *testing.T) {
	listed := append(metaTools(), mcpx.Tool{Name: "has space", InputSchema: json.RawMessage(`{"type":"object"}`)},
		mcpx.Tool{Name: "", InputSchema: json.RawMessage(`{"type":"object"}`)})
	svc, _, tools, _ := syncFixture(t, listResult{tools: listed})

	result, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, 6, result.Discovered)
	require.Equal(t, 2, result.Dropped)
	require.Empty(t, tools.byName("has space").Name)
}

func TestRefresh_AStaleSessionIsRecreatedOnceAndTheListRetried(t *testing.T) {
	svc, w, _, lister := syncFixture(t,
		listResult{err: errors.ErrMCPUnavailable.WithDetails(map[string]any{"reason": "session_gone"})},
		listResult{tools: metaTools()})

	result, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, 6, result.Listed)
	require.Len(t, w.created, 2, "a second REST session replaced the dead one")
	require.Len(t, lister.endpoints, 2)
	require.NotEqual(t, lister.endpoints[0].URL, lister.endpoints[1].URL)
	require.Equal(t, lister.endpoints[1].URL, w.connections[tenantA].MCPURL)
}

func TestRefresh_ASecondStaleAnswerIsComposioUnavailable(t *testing.T) {
	gone := errors.ErrMCPUnavailable.WithDetails(map[string]any{"reason": "session_gone"})
	svc, w, _, lister := syncFixture(t, listResult{err: gone})

	_, err := svc.Refresh(ctxOf(tenantA))

	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
	require.Len(t, lister.endpoints, 2, "one retry, not a loop")
	require.Len(t, w.created, 2)
	require.Equal(t, composiomodel.StatusUnavailable, w.connections[tenantA].Status)
}

func TestRefresh_ErrorsAreComposioCodesAndStoreTheStatus(t *testing.T) {
	cases := []struct {
		name   string
		cause  error
		want   error
		status composiomodel.Status
	}{
		{"key rejected by the MCP endpoint", errors.ErrMCPAuthRequired, errors.ErrComposioRejected, composiomodel.StatusRejected},
		{"unreachable", errors.ErrMCPUnavailable, errors.ErrComposioUnavailable, composiomodel.StatusUnavailable},
		{"destination refused", errors.ErrMCPDestinationRejected, errors.ErrComposioUnavailable, composiomodel.StatusUnavailable},
		{"bad response", errors.ErrMCPResponseInvalid, errors.ErrComposioUnavailable, composiomodel.StatusUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, w, _, _ := syncFixture(t, listResult{err: tc.cause})
			_, err := svc.Refresh(ctxOf(tenantA))
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, tc.status, w.connections[tenantA].Status)
			require.NotContains(t, err.Error(), keyOne)
		})
	}
}

func TestRefresh_NeedsKeyAndToolkits(t *testing.T) {
	svc, _, _, _ := syncFixture(t, listResult{tools: metaTools()})
	_, err := svc.Refresh(ctxOf(tenantB))
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured, "org B never stored a key")
}

func TestOpenEndpoint_RenewOnlyReplacesTheSessionTheCallerSaw(t *testing.T) {
	svc, w, _, _ := syncFixture(t, listResult{tools: metaTools()})
	first, firstRef, err := svc.OpenEndpoint(ctxOf(tenantA))
	require.NoError(t, err)
	require.Equal(t, w.connections[tenantA].MCPURL, first.URL)

	second, secondRef, err := svc.RenewEndpoint(ctxOf(tenantA), firstRef)
	require.NoError(t, err)
	require.NotEqual(t, firstRef, secondRef)
	require.NotEqual(t, first.URL, second.URL)
	require.Len(t, w.created, 2)

	// A concurrent run that also saw the first session finds the new one and creates nothing.
	third, thirdRef, err := svc.RenewEndpoint(ctxOf(tenantA), firstRef)
	require.NoError(t, err)
	require.Equal(t, secondRef, thirdRef)
	require.Equal(t, second.URL, third.URL)
	require.Len(t, w.created, 2)
}

func toolNames(views []appmodel.ToolView) []string {
	var names []string
	for _, view := range views {
		names = append(names, view.ModelName)
	}
	return names
}

func TestSettings_CarryTheStoredToolsSortedWithTheirVerbatimNames(t *testing.T) {
	svc, _, _, _ := syncFixture(t, listResult{tools: metaTools()})

	before, err := svc.Settings(ctxOf(tenantA))
	require.NoError(t, err)
	require.Empty(t, before.Tools, "nothing is stored before the first refresh")

	_, err = svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)
	after, err := svc.Settings(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, []string{composiomodel.ToolGetToolSchemas, composiomodel.ToolManageConnection, composiomodel.ToolMultiExecute,
		composiomodel.ToolRemoteBash, composiomodel.ToolRemoteWorkbench, composiomodel.ToolSearchTools}, toolNames(after.Tools), "R3: verbatim, by name")
	for _, view := range after.Tools {
		require.NotNil(t, view.External)
		require.Equal(t, appmodel.SourceKindComposio, view.External.Kind)
	}
}

func TestSetToolkits_ResponseAlsoCarriesTheStoredTools(t *testing.T) {
	svc, _, _, _ := syncFixture(t, listResult{tools: metaTools()})
	_, err := svc.Refresh(ctxOf(tenantA))
	require.NoError(t, err)

	settings, err := svc.SetToolkits(ctxOf(tenantA), []string{"github", "gmail"})

	require.NoError(t, err)
	require.Len(t, settings.Tools, 6, "a toolkit change drops the session, not the stored tools")
}

func TestSettings_UnconfiguredOrgHasNoTools(t *testing.T) {
	svc, _, _, _ := syncFixture(t, listResult{tools: metaTools()})
	settings, err := svc.Settings(ctxOf(tenantB))
	require.NoError(t, err)
	require.False(t, settings.HasKey)
	require.Empty(t, settings.Tools)
}
