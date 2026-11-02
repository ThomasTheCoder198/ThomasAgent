package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	stderrors "errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const outputCap = 4096

type fakeServers struct {
	servers map[uuid.UUID]mcpmodel.Server
	err     error
}

func (f *fakeServers) Get(_ context.Context, id uuid.UUID) (mcpmodel.Server, error) {
	if f.err != nil {
		return mcpmodel.Server{}, f.err
	}
	return f.servers[id], nil
}

type recordedToolLog struct {
	mu    sync.Mutex
	calls []calllog.ToolCall
}

func (r *recordedToolLog) Tool(_ context.Context, call calllog.ToolCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call)
}

// countingDialer counts Connect calls and can hold every dial until released, so a race has time to happen.
type countingDialer struct {
	mu       sync.Mutex
	dials    int
	sessions []*callSession
	err      error
	gate     chan struct{}
	result   mcpx.CallResult
	callErr  error
}

type callSession struct {
	closed atomic.Bool
	calls  atomic.Int32
	result mcpx.CallResult
	err    error
}

func (s *callSession) ListTools(context.Context) ([]mcpx.Tool, error) { return nil, nil }
func (s *callSession) CallTool(context.Context, string, json.RawMessage, ...mcpx.CallOption) (mcpx.CallResult, error) {
	s.calls.Add(1)
	return s.result, s.err
}
func (s *callSession) Close() error { s.closed.Store(true); return nil }

func (d *countingDialer) Connect(ctx context.Context, _ mcpx.Endpoint) (mcpx.Session, error) {
	d.mu.Lock()
	d.dials++
	gate, err := d.gate, d.err
	d.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		return nil, err
	}
	s := &callSession{result: d.result, err: d.callErr}
	d.mu.Lock()
	d.sessions = append(d.sessions, s)
	d.mu.Unlock()
	return s, nil
}

func (d *countingDialer) dialCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dials
}

// recordedMarker records the health writes of the caller (MarkUnreachable).
type recordedMarker struct {
	mu    sync.Mutex
	marks []mark
	err   error
}

type mark struct {
	serverID uuid.UUID
	code     string
}

func (r *recordedMarker) MarkUnreachable(_ context.Context, serverID uuid.UUID, code string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.marks = append(r.marks, mark{serverID, code})
	return r.err
}

func (r *recordedMarker) recorded() []mark {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]mark(nil), r.marks...)
}

type fixture struct {
	marker  *recordedMarker
	factory *mcpclient.RunCallerFactory
	dialer  *countingDialer
	toolLog *recordedToolLog
	logs    *bytes.Buffer
	tool    appmodel.OfferedExternalTool
}

func newFixture(d *countingDialer) fixture {
	server := mcpmodel.Server{ID: uuid.New(), Slug: "sample", Name: "Sample", URL: "https://mcp.example.com/secret/path?token=urlsecret", Transport: mcpx.TransportStreamableHTTP}
	var logs bytes.Buffer
	toolLog := &recordedToolLog{}
	marker := &recordedMarker{}
	factory := mcpclient.NewRunCallerFactory(d, &fakeServers{servers: map[uuid.UUID]mcpmodel.Server{server.ID: server}}, &fakeHeaders{}, marker, outputCap, toolLog, slog.New(slog.NewJSONHandler(&logs, nil)))
	return fixture{marker: marker, factory: factory, dialer: d, toolLog: toolLog, logs: &logs,
		tool: appmodel.OfferedExternalTool{ServerID: server.ID, ServerSlug: "sample", Name: "get_time", ModelName: "mcp_sample_get_time"}}
}

func TestRunCaller_TwoCallsToOneServerShareOneSessionAndCloseEndsIt(t *testing.T) {
	d := &countingDialer{result: mcpx.CallResult{ModelText: "<tool_output>\nok\n</tool_output>", UIOutput: json.RawMessage(`{}`)}}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())

	for range 2 {
		result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.NoError(t, err)
		require.Contains(t, result.ModelText, "ok")
	}
	require.Equal(t, 1, d.dialCount())
	require.EqualValues(t, 2, d.sessions[0].calls.Load())
	require.False(t, d.sessions[0].closed.Load())

	require.NoError(t, caller.Close(t.Context()))
	require.True(t, d.sessions[0].closed.Load())
	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable, "a closed caller never dials again")
	require.Equal(t, 1, d.dialCount())
}

func TestRunCaller_ConcurrentFirstCallsDialOnce(t *testing.T) {
	d := &countingDialer{gate: make(chan struct{}), result: mcpx.CallResult{ModelText: "x", UIOutput: json.RawMessage(`{}`)}}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
			require.NoError(t, err)
		}()
	}
	require.Eventually(t, func() bool { return d.dialCount() >= 1 }, time.Second, time.Millisecond)
	time.Sleep(20 * time.Millisecond) // the other seven are waiting on the one dial, not starting their own
	close(d.gate)
	wg.Wait()
	require.Equal(t, 1, d.dialCount())
	require.EqualValues(t, 8, d.sessions[0].calls.Load())
}

func TestRunCaller_AFailedDialIsRememberedForTheRunAndMarkedOnce(t *testing.T) {
	d := &countingDialer{err: errors.ErrMCPUnavailable}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	d.mu.Lock()
	d.err = nil // the server comes back, but the run does not reconnect (R8)
	d.mu.Unlock()
	for range 2 {
		_, err = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	}
	require.Equal(t, 1, d.dialCount(), "later calls answer at once without dialing")
	require.Equal(t, []mark{{f.tool.ServerID, "MCP_UNAVAILABLE"}}, f.marker.recorded(), "the status is written once")
	require.Len(t, f.toolLog.calls, 3, "every call is still logged")
}

func TestRunCaller_AnUnauthorizedDialIsRememberedAsAuthRequired(t *testing.T) {
	d := &countingDialer{err: errors.ErrMCPAuthRequired}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	for range 2 {
		_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	}
	require.Equal(t, 1, d.dialCount())
	require.Equal(t, []mark{{f.tool.ServerID, "MCP_AUTH_REQUIRED"}}, f.marker.recorded())
}

func TestRunCaller_A5xxOnTheCallDropsTheServerForTheRest(t *testing.T) {
	d := &countingDialer{callErr: errors.ErrMCPUnavailable}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	for range 2 {
		_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	}
	require.EqualValues(t, 1, d.sessions[0].calls.Load(), "the second call never reaches the server")
	require.Len(t, f.marker.recorded(), 1)
}

func TestRunCaller_AnotherServerStillWorksAfterOneFails(t *testing.T) {
	d := &countingDialer{result: mcpx.CallResult{ModelText: "ok", UIOutput: json.RawMessage(`{}`)}}
	f := newFixture(d)
	other := f.tool
	other.ServerID = uuid.New()
	bad := &countingDialer{err: errors.ErrMCPUnavailable}
	failing := newFixture(bad)
	// One factory serves both servers: the dialer fails only for the first server's URL.
	servers := &fakeServers{servers: map[uuid.UUID]mcpmodel.Server{
		failing.tool.ServerID: {ID: failing.tool.ServerID, Slug: "down", URL: "https://down.example.com/", Transport: mcpx.TransportStreamableHTTP},
		other.ServerID:        {ID: other.ServerID, Slug: "up", URL: "https://up.example.com/", Transport: mcpx.TransportStreamableHTTP},
	}}
	marker := &recordedMarker{}
	factory := mcpclient.NewRunCallerFactory(urlDialer{fail: "down.example.com", ok: d, err: errors.ErrMCPUnavailable}, servers, &fakeHeaders{}, marker, outputCap, &recordedToolLog{}, nil)
	caller := factory.NewRunCaller(t.Context())

	_, err := caller.Call(t.Context(), failing.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	_, err = caller.Call(t.Context(), other, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Len(t, marker.recorded(), 1)
	require.Equal(t, failing.tool.ServerID, marker.recorded()[0].serverID)
}

// urlDialer fails the dial for one host and delegates the rest.
type urlDialer struct {
	fail string
	ok   mcpx.Dialer
	err  error
}

func (u urlDialer) Connect(ctx context.Context, ep mcpx.Endpoint) (mcpx.Session, error) {
	if strings.Contains(ep.URL, u.fail) {
		return nil, u.err
	}
	return u.ok.Connect(ctx, ep)
}

// Found on the real stack: a stopped server made the guard fail the dial with MCP_UNAVAILABLE caused by the connect
// deadline's cancellation. That is the server's failure, not a Stop: the code must survive and the server be dropped.
func TestRunCaller_AnUnavailableDialCausedByTheConnectDeadlineIsNotAStop(t *testing.T) {
	d := &countingDialer{err: errors.ErrMCPUnavailable.WithCause(context.Canceled)}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	for range 2 {
		_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.ErrorIs(t, err, errors.ErrMCPUnavailable)
		require.NotErrorIs(t, err, context.Canceled)
	}
	require.Equal(t, 1, d.dialCount())
	require.Equal(t, []mark{{f.tool.ServerID, "MCP_UNAVAILABLE"}}, f.marker.recorded())
}

func TestRunCaller_ToolFailedValidationAndAStopDoNotDropTheServer(t *testing.T) {
	for _, callErr := range []error{errors.ErrMCPToolFailed, errors.ErrMCPResponseInvalid, context.Canceled} {
		d := &countingDialer{callErr: callErr, result: mcpx.CallResult{IsError: true}}
		f := newFixture(d)
		caller := f.factory.NewRunCaller(t.Context())
		_, _ = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		_, _ = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
		require.EqualValues(t, 2, d.sessions[0].calls.Load(), "%v: the server is not dropped", callErr)
		require.Empty(t, f.marker.recorded(), "%v: no status written", callErr)
	}
}

func TestRunCaller_AStatusWriteFailureStillAnswersWithTheServersError(t *testing.T) {
	d := &countingDialer{err: errors.ErrMCPUnavailable}
	f := newFixture(d)
	f.marker.err = stderrors.New("db down")
	_, err := f.factory.NewRunCaller(t.Context()).Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable, "a failed health write never hides the tool's own failure")
}

func TestRunCaller_IsErrorKeepsTheResultAndReturnsToolFailed(t *testing.T) {
	d := &countingDialer{result: mcpx.CallResult{IsError: true, ModelText: "<tool_output>\nboom\n</tool_output>"}, callErr: errors.ErrMCPToolFailed}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	result, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPToolFailed)
	require.True(t, result.IsError)
}

func TestRunCaller_StopKeepsContextCanceledAndADeadlineIsUnavailable(t *testing.T) {
	d := &countingDialer{callErr: context.Canceled}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := caller.Call(ctx, f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, context.Canceled, "a Stop is not the server's failure")

	d2 := &countingDialer{callErr: context.DeadlineExceeded}
	f2 := newFixture(d2)
	_, err = f2.factory.NewRunCaller(t.Context()).Call(t.Context(), f2.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
}

func TestRunCaller_LogsOneBoundedLineAndOneToolCallPerCall(t *testing.T) {
	d := &countingDialer{result: mcpx.CallResult{ModelText: "<tool_output>\nsecret-output\n</tool_output>", UIOutput: json.RawMessage(`{}`)}}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(requestid.NewContext(t.Context(), "req-abc"))
	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{"note":"secret-input"}`))
	require.NoError(t, err)

	var line map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(f.logs.Bytes()), &line))
	require.Equal(t, "mcp call", line["msg"])
	require.Equal(t, "sample", line["server"])
	require.Equal(t, "get_time", line["tool"])
	require.Equal(t, "ok", line["status"])
	require.Contains(t, line, "duration_ms")
	require.NotContains(t, f.logs.String(), "secret-input")
	require.NotContains(t, f.logs.String(), "secret-output")
	require.NotContains(t, f.logs.String(), "urlsecret")

	require.Len(t, f.toolLog.calls, 1)
	require.Equal(t, calllog.ToolCall{App: "sample", Tool: "get_time", MetricLabel: "mcp", Duration: f.toolLog.calls[0].Duration}, f.toolLog.calls[0])
}

func TestRunCaller_FailedCallLogsTheCodeAndTheToolCallCarriesIt(t *testing.T) {
	d := &countingDialer{err: errors.ErrMCPAuthRequired}
	f := newFixture(d)
	_, err := f.factory.NewRunCaller(t.Context()).Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	require.Contains(t, f.logs.String(), `"status":"error"`)
	require.Contains(t, f.logs.String(), `"error_code":"MCP_AUTH_REQUIRED"`)
	require.Equal(t, "MCP_AUTH_REQUIRED", f.toolLog.calls[0].ErrorCode)
}

// R17: a third party never receives X-Request-Id, whatever the context carries. The whole chain is real here: the
// instrumented transport from the composition root over a live MCP server.
func TestRunCaller_NoRequestIDHeaderReachesTheServer(t *testing.T) {
	var mu sync.Mutex
	var seen [][]string
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "get_time", InputSchema: json.RawMessage(`{"type":"object"}`)}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "noon"}}}, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Values(requestid.Header))
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	cfg := config.MCPConfig{ConnectTimeout: time.Second, ToolTimeout: time.Second, MaxResponseBytes: 1 << 20, ListMaxPages: 3}
	client := &http.Client{Transport: outbound.Instrument(http.DefaultTransport, outbound.TargetMCP, nil, false)}
	dialer := mcpx.NewDialer(client, cfg, nil)
	row := mcpmodel.Server{ID: uuid.New(), Slug: "sample", Name: "Sample", URL: ts.URL, Transport: mcpx.TransportStreamableHTTP}
	factory := mcpclient.NewRunCallerFactory(dialer, &fakeServers{servers: map[uuid.UUID]mcpmodel.Server{row.ID: row}}, &fakeHeaders{}, &recordedMarker{}, outputCap, &recordedToolLog{}, nil)
	ctx := requestid.NewContext(t.Context(), requestid.NewRequest())
	caller := factory.NewRunCaller(ctx)
	defer func() { _ = caller.Close(ctx) }()

	result, err := caller.Call(ctx, appmodel.OfferedExternalTool{ServerID: row.ID, ServerSlug: "sample", Name: "get_time"}, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Contains(t, result.ModelText, "noon")
	mu.Lock()
	defer mu.Unlock()
	require.NotEmpty(t, seen)
	for _, values := range seen {
		require.Empty(t, values, "the server saw an X-Request-Id")
	}
}
