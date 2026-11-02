package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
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

type fixture struct {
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
	factory := mcpclient.NewRunCallerFactory(d, &fakeServers{servers: map[uuid.UUID]mcpmodel.Server{server.ID: server}}, &fakeHeaders{}, outputCap, toolLog, slog.New(slog.NewJSONHandler(&logs, nil)))
	return fixture{factory: factory, dialer: d, toolLog: toolLog, logs: &logs,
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

func TestRunCaller_AFailedDialIsNotCached(t *testing.T) {
	d := &countingDialer{err: errors.ErrMCPUnavailable}
	f := newFixture(d)
	caller := f.factory.NewRunCaller(t.Context())
	_, err := caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	d.mu.Lock()
	d.err = nil
	d.mu.Unlock()
	_, err = caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.NoError(t, err, "remembering a failed server belongs to 3b.3-3; here the next call dials again")
	require.Equal(t, 2, d.dialCount())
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
	factory := mcpclient.NewRunCallerFactory(dialer, &fakeServers{servers: map[uuid.UUID]mcpmodel.Server{row.ID: row}}, &fakeHeaders{}, outputCap, &recordedToolLog{}, nil)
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
