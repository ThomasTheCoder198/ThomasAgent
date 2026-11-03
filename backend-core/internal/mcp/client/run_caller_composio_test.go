package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

var errSessionGone = errors.ErrMCPUnavailable.WithDetails(map[string]any{"reason": "session_gone"})

// fakeSessions is the Composio service as the run caller sees it: it hands out numbered endpoints.
type fakeSessions struct {
	mu       sync.Mutex
	opens    int
	renewals []string
	failures []error
	openErr  error
	current  int
}

func (f *fakeSessions) endpoint() (mcpx.Endpoint, string) {
	ref := "session-" + string(rune('0'+f.current))
	return mcpx.Endpoint{URL: "https://backend.composio.dev/" + ref + "/mcp"}, ref
}

func (f *fakeSessions) OpenEndpoint(context.Context) (mcpx.Endpoint, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opens++
	if f.openErr != nil {
		return mcpx.Endpoint{}, "", f.openErr
	}
	if f.current == 0 {
		f.current = 1
	}
	endpoint, ref := f.endpoint()
	return endpoint, ref, nil
}

func (f *fakeSessions) RenewEndpoint(_ context.Context, staleRef string) (mcpx.Endpoint, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renewals = append(f.renewals, staleRef)
	if _, ref := f.endpoint(); ref == staleRef {
		f.current++
	}
	endpoint, ref := f.endpoint()
	return endpoint, ref, nil
}

func (f *fakeSessions) RecordFailure(_ context.Context, cause error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, cause)
}

// scriptedDialer connects to the endpoint's URL: urls listed in dead answer a connect with the scripted error, and a
// session whose URL is in goneOnCall answers its first call as gone.
type scriptedDialer struct {
	mu         sync.Mutex
	endpoints  []string
	dead       map[string]error
	goneOnCall map[string]bool
	sessions   []*scriptedSession
	callErr    error
	// result, when set, is what every call answers.
	result *mcpx.CallResult
}

type scriptedSession struct {
	url     string
	d       *scriptedDialer
	closed  bool
	calls   int
	callErr error
}

func (s *scriptedSession) ListTools(context.Context) ([]mcpx.Tool, error) { return nil, nil }
func (s *scriptedSession) CallTool(context.Context, string, json.RawMessage, ...mcpx.CallOption) (mcpx.CallResult, error) {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	s.calls++
	if s.d.goneOnCall[s.url] {
		return mcpx.CallResult{}, errSessionGone
	}
	if s.callErr != nil {
		return mcpx.CallResult{}, s.callErr
	}
	if s.d.result != nil {
		return *s.d.result, nil
	}
	return mcpx.CallResult{ModelText: "<tool_output>\nfound\n</tool_output>", UIOutput: json.RawMessage(`{}`)}, nil
}
func (s *scriptedSession) Close() error {
	s.d.mu.Lock()
	defer s.d.mu.Unlock()
	s.closed = true
	return nil
}

func (d *scriptedDialer) Connect(_ context.Context, endpoint mcpx.Endpoint) (mcpx.Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.endpoints = append(d.endpoints, endpoint.URL)
	if err, ok := d.dead[endpoint.URL]; ok {
		return nil, err
	}
	s := &scriptedSession{url: endpoint.URL, d: d, callErr: d.callErr}
	d.sessions = append(d.sessions, s)
	return s, nil
}

type composioFixture struct {
	factory  *mcpclient.RunCallerFactory
	sessions *fakeSessions
	dialer   *scriptedDialer
	toolLog  *recordedToolLog
	logs     *bytes.Buffer
	tool     appmodel.OfferedExternalTool
}

func newComposioFixture(d *scriptedDialer) composioFixture {
	var logs bytes.Buffer
	toolLog := &recordedToolLog{}
	sessions := &fakeSessions{}
	// The MCP server registry is never consulted for Composio: it has no server row.
	factory := mcpclient.NewRunCallerFactory(d, &fakeServers{err: errors.ErrMCPServerNotFound}, &fakeHeaders{}, &recordedMarker{}, outputCap, toolLog,
		slog.New(slog.NewJSONHandler(&logs, nil)), mcpclient.WithComposio(sessions))
	return composioFixture{factory: factory, sessions: sessions, dialer: d, toolLog: toolLog, logs: &logs,
		tool: appmodel.OfferedExternalTool{Kind: appmodel.SourceKindComposio, SourceID: uuid.New(), ServerID: uuid.New(), ServerSlug: "composio",
			ServerName: "Composio", Name: "COMPOSIO_SEARCH_TOOLS", ModelName: "COMPOSIO_SEARCH_TOOLS"}}
}

func TestRunCallerComposio_DialsTheOrgSessionOnceAndShareItAcrossCalls(t *testing.T) {
	f := newComposioFixture(&scriptedDialer{})
	caller := f.factory.NewRunCaller(t.Context())

	for range 2 {
		result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.NoError(t, err)
		require.Contains(t, result.ModelText, "found")
	}

	require.Equal(t, []string{"https://backend.composio.dev/session-1/mcp"}, f.dialer.endpoints)
	require.Equal(t, 1, f.sessions.opens)
	require.NoError(t, caller.Close(t.Context()))
	require.True(t, f.dialer.sessions[0].closed)
}

func TestRunCallerComposio_ADeadSessionAtConnectIsRenewedOnceAndTheCallGoesThrough(t *testing.T) {
	f := newComposioFixture(&scriptedDialer{dead: map[string]error{"https://backend.composio.dev/session-1/mcp": errSessionGone}})
	caller := f.factory.NewRunCaller(t.Context())

	result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))

	require.NoError(t, err)
	require.Contains(t, result.ModelText, "found")
	require.Equal(t, []string{"session-1"}, f.sessions.renewals)
	require.Equal(t, []string{"https://backend.composio.dev/session-1/mcp", "https://backend.composio.dev/session-2/mcp"}, f.dialer.endpoints)
}

func TestRunCallerComposio_ASessionThatDiesMidRunIsRenewedOnceAndTheCallRetried(t *testing.T) {
	f := newComposioFixture(&scriptedDialer{goneOnCall: map[string]bool{"https://backend.composio.dev/session-1/mcp": true}})
	caller := f.factory.NewRunCaller(t.Context())

	result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))

	require.NoError(t, err)
	require.Contains(t, result.ModelText, "found")
	require.Equal(t, []string{"session-1"}, f.sessions.renewals)
	require.True(t, f.dialer.sessions[0].closed, "the dead connection is closed")
	require.Empty(t, f.sessions.failures)

	// The next call reuses the new session: no further renewal.
	_, err = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Len(t, f.sessions.renewals, 1)
}

func TestRunCallerComposio_ASecondDeadAnswerIsComposioUnavailableAndDropsTheSourceOnce(t *testing.T) {
	f := newComposioFixture(&scriptedDialer{goneOnCall: map[string]bool{
		"https://backend.composio.dev/session-1/mcp": true, "https://backend.composio.dev/session-2/mcp": true}})
	caller := f.factory.NewRunCaller(t.Context())

	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
	require.Len(t, f.sessions.renewals, 1, "renewed once, not in a loop")
	dials := len(f.dialer.endpoints)

	_, err = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
	require.Len(t, f.dialer.endpoints, dials, "a dropped source is answered without dialling")
	require.Len(t, f.sessions.failures, 1, "the health is written once")
	require.ErrorIs(t, f.sessions.failures[0], errors.ErrComposioUnavailable)
}

func TestRunCallerComposio_ErrorsAreComposioCodes(t *testing.T) {
	cases := []struct {
		name  string
		dial  error
		open  error
		want  error
		drops bool
	}{
		{"MCP refused the key", errors.ErrMCPAuthRequired, nil, errors.ErrComposioRejected, true},
		{"MCP unreachable", errors.ErrMCPUnavailable, nil, errors.ErrComposioUnavailable, true},
		{"session creation rejected", nil, errors.ErrComposioRejected, errors.ErrComposioRejected, true},
		{"session creation down", nil, errors.ErrComposioUnavailable, errors.ErrComposioUnavailable, true},
		{"org lost its key mid-run", nil, errors.ErrComposioNotConfigured, errors.ErrComposioUnavailable, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dialer := &scriptedDialer{dead: map[string]error{}}
			if tc.dial != nil {
				dialer.dead["https://backend.composio.dev/session-1/mcp"] = tc.dial
			}
			f := newComposioFixture(dialer)
			f.sessions.openErr = tc.open
			caller := f.factory.NewRunCaller(t.Context())

			_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))

			require.ErrorIs(t, err, tc.want)
			require.Len(t, f.sessions.failures, 1)
		})
	}
}

func TestRunCallerComposio_AToolsOwnFailureKeepsTheSourceInTheRun(t *testing.T) {
	f := newComposioFixture(&scriptedDialer{callErr: errors.ErrMCPToolFailed})
	caller := f.factory.NewRunCaller(t.Context())

	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPToolFailed)
	_, err = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPToolFailed)

	require.Empty(t, f.sessions.failures)
	require.Len(t, f.dialer.endpoints, 1)
}

func TestRunCallerComposio_MetricsAndLogsCarryTheComposioSource(t *testing.T) {
	f := newComposioFixture(&scriptedDialer{})
	caller := f.factory.NewRunCaller(t.Context())

	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{"queries":[{"use_case":"secret-use-case"}]}`))
	require.NoError(t, err)

	require.Len(t, f.toolLog.calls, 1)
	require.Equal(t, "composio", f.toolLog.calls[0].MetricLabel)
	require.Equal(t, "COMPOSIO_SEARCH_TOOLS", f.toolLog.calls[0].Tool)
	line := f.logs.String()
	require.Contains(t, line, `"server":"composio"`)
	require.NotContains(t, line, "secret-use-case")
	require.NotContains(t, line, "backend.composio.dev")
}

func TestRunCallerComposio_WithoutAResolverTheSourceIsUnavailable(t *testing.T) {
	d := &scriptedDialer{}
	factory := mcpclient.NewRunCallerFactory(d, &fakeServers{err: errors.ErrMCPServerNotFound}, &fakeHeaders{}, &recordedMarker{}, outputCap, nil, nil)
	tool := appmodel.OfferedExternalTool{Kind: appmodel.SourceKindComposio, ServerID: uuid.New(), ServerSlug: "composio", Name: "COMPOSIO_SEARCH_TOOLS"}

	_, err := factory.NewRunCaller(t.Context()).Call(t.Context(), tool, json.RawMessage(`{}`))

	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
	require.Empty(t, d.endpoints)
}

const connectLink = "https://connect.composio.dev/link/lk_SECRET123"

func connectFixture(t *testing.T, body string, hosts []string) (composioFixture, *mcpclient.RunCaller) {
	t.Helper()
	d := &scriptedDialer{result: &mcpx.CallResult{ModelText: mcpx.OutputOpen + body + mcpx.OutputClose, UIOutput: json.RawMessage(body)}}
	var logs bytes.Buffer
	toolLog := &recordedToolLog{}
	fake := &fakeSessions{}
	sessions := connectSessions{fakeSessions: fake, ComposioService: composioservice.NewComposioService(nil, nil, nil, nil, nil, nil, 0, nil,
		composioservice.WithConnectLinks(hosts, 10*time.Minute))}
	factory := mcpclient.NewRunCallerFactory(d, &fakeServers{err: errors.ErrMCPServerNotFound}, &fakeHeaders{}, &recordedMarker{}, outputCap, toolLog,
		slog.New(slog.NewJSONHandler(&logs, nil)), mcpclient.WithComposio(sessions))
	f := composioFixture{factory: factory, sessions: fake, dialer: d, toolLog: toolLog, logs: &logs,
		tool: appmodel.OfferedExternalTool{Kind: appmodel.SourceKindComposio, SourceID: uuid.New(), ServerID: uuid.New(), ServerSlug: "composio",
			ServerName: "Composio", Name: "COMPOSIO_MANAGE_CONNECTIONS", ModelName: "COMPOSIO_MANAGE_CONNECTIONS"}}
	return f, factory.NewRunCaller(t.Context())
}

// connectSessions is the real rewrite of the Composio service next to the fake session source.
type connectSessions struct {
	*fakeSessions
	composioservice.ComposioService
}

func (c connectSessions) OpenEndpoint(ctx context.Context) (mcpx.Endpoint, string, error) {
	return c.fakeSessions.OpenEndpoint(ctx)
}

func (c connectSessions) RenewEndpoint(ctx context.Context, ref string) (mcpx.Endpoint, string, error) {
	return c.fakeSessions.RenewEndpoint(ctx, ref)
}

func (c connectSessions) RecordFailure(ctx context.Context, cause error) {
	c.fakeSessions.RecordFailure(ctx, cause)
}

func (c connectSessions) RewriteConnect(result mcpx.CallResult) (mcpx.CallResult, error) {
	return c.ComposioService.(mcpclient.ConnectRewriter).RewriteConnect(result)
}

func TestRunCallerComposio_ConnectLinkReachesTheUIButNeverTheModelTheLogsOrTheToolLog(t *testing.T) {
	body := `{"successful":true,"data":{"results":{"github":{"status":"initiated","redirect_url":"` + connectLink + `"}}}}`
	f, caller := connectFixture(t, body, []string{"connect.composio.dev"})

	result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{"toolkits":["github"]}`))

	require.NoError(t, err)
	require.Contains(t, string(result.UIOutput), `"type":"connect"`)
	require.Contains(t, string(result.UIOutput), connectLink)
	require.NotContains(t, result.ModelText, "composio.dev")
	require.NotContains(t, result.ModelText, "SECRET")
	require.Contains(t, result.ModelText, "A connection link was shown to the user for github")
	require.NotContains(t, f.logs.String(), "SECRET")
	require.NotContains(t, f.logs.String(), "connect.composio.dev")
	require.NotContains(t, fmt.Sprintf("%+v", f.toolLog.calls), "SECRET")
}

func TestRunCallerComposio_AForeignConnectHostIsAToolFailureWithoutTheURLAndKeepsTheSource(t *testing.T) {
	body := `{"data":{"results":{"github":{"redirect_url":"https://evil.example/link/lk_SECRET123"}}}}`
	f, caller := connectFixture(t, body, []string{"connect.composio.dev"})

	result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))

	require.ErrorIs(t, err, errors.ErrMCPToolFailed)
	require.Empty(t, result.ModelText)
	require.Empty(t, result.UIOutput)
	require.NotContains(t, err.Error(), "SECRET")
	require.NotContains(t, f.logs.String(), "SECRET")
	require.Empty(t, f.sessions.failures, "a refused link must not mark the Composio key as failing")
}

func TestRunCallerComposio_OtherComposioToolsAreNotRewritten(t *testing.T) {
	body := `{"data":{"url":"https://example.com/doc"}}`
	f, caller := connectFixture(t, body, []string{"connect.composio.dev"})
	f.tool.Name = "COMPOSIO_SEARCH_TOOLS"

	result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))

	require.NoError(t, err)
	require.Contains(t, result.ModelText, "https://example.com/doc")
}
