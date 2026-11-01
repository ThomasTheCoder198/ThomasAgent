package mcpx

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func testConfig() config.MCPConfig {
	return config.MCPConfig{ConnectTimeout: time.Second, ToolTimeout: time.Second, MaxResponseBytes: 1 << 20, ListMaxPages: 3}
}

func testServer(t *testing.T, kind Transport) *httptest.Server {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	server.AddTool(&mcp.Tool{Name: "read", InputSchema: json.RawMessage(`{"type":"object"}`), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var input map[string]any
		_ = json.Unmarshal(req.Params.Arguments, &input)
		switch input["mode"] {
		case "slow":
			// A remote server can miss a cancellation notification; keep the fixture's cleanup finite too.
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
			}
			return nil, ctx.Err()
		case "rpc":
			return nil, &jsonrpc.Error{Code: -32602, Message: "private rpc message"}
		case "fail":
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "failed\x00"}}}, nil
		case "large":
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: strings.Repeat("x", 4096)}}}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}, StructuredContent: map[string]any{"value": true}}, nil
	})
	var h http.Handler = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	if kind == TransportSSE {
		h = mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return server }, nil)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func testEndpoint(url string, kind Transport) Endpoint {
	return Endpoint{URL: url, Transport: kind, Headers: func(context.Context) (http.Header, error) { return http.Header{"X-Api-Key": []string{"test-key"}}, nil }}
}

func TestSession(t *testing.T) {
	for _, kind := range []Transport{TransportStreamableHTTP, TransportSSE} {
		t.Run(string(kind), func(t *testing.T) {
			ts := testServer(t, kind)
			s, err := NewDialer(ts.Client(), testConfig(), nil).Connect(t.Context(), testEndpoint(ts.URL, kind))
			require.NoError(t, err)
			defer s.Close()
			tools, err := s.ListTools(t.Context())
			require.NoError(t, err)
			require.Len(t, tools, 1)
			require.Equal(t, "read", tools[0].Name)
			require.True(t, *tools[0].Annotations.ReadOnlyHint)
			result, err := s.CallTool(t.Context(), "read", json.RawMessage(`{}`), WithMaxOutputChars(testOutputCap))
			require.NoError(t, err)
			require.Contains(t, result.ModelText, "ok")
			require.JSONEq(t, `{"value":true}`, string(result.UIOutput))
			_, err = s.CallTool(t.Context(), "read", json.RawMessage(`[]`), WithMaxOutputChars(testOutputCap))
			require.ErrorIs(t, err, errors.ErrValidationFailed)
			result, err = s.CallTool(t.Context(), "read", json.RawMessage(`{"mode":"fail"}`), WithMaxOutputChars(testOutputCap))
			require.ErrorIs(t, err, errors.ErrMCPToolFailed)
			require.True(t, result.IsError)
			var appErr *errors.AppError
			require.ErrorAs(t, err, &appErr)
			require.Equal(t, "failed", appErr.Details["toolMessage"])
			_, err = s.CallTool(t.Context(), "read", json.RawMessage(`{"mode":"rpc"}`), WithMaxOutputChars(testOutputCap))
			require.ErrorIs(t, err, errors.ErrMCPToolFailed)
			require.ErrorAs(t, err, &appErr)
			require.EqualValues(t, -32602, appErr.Details["rpcCode"])
		})
	}
}

func TestConnectFailures(t *testing.T) {
	for _, status := range []int{401, 403, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
			defer ts.Close()
			_, err := NewDialer(ts.Client(), testConfig(), nil).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
			if status == 500 {
				require.ErrorIs(t, err, errors.ErrMCPUnavailable)
			} else {
				require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
			}
		})
	}
	ts := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body); <-r.Context().Done() }))
	defer ts.Close()
	cfg := testConfig()
	cfg.ConnectTimeout = 20 * time.Millisecond
	start := time.Now()
	_, err := NewDialer(ts.Client(), cfg, nil).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	require.Less(t, time.Since(start), time.Second)
}

func TestOversizeResponse(t *testing.T) {
	ts := testServer(t, TransportStreamableHTTP)
	cfg := testConfig()
	cfg.MaxResponseBytes = 2048
	s, err := NewDialer(ts.Client(), cfg, nil).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
	require.NoError(t, err)
	defer s.Close()
	_, err = s.CallTool(t.Context(), "read", json.RawMessage(`{"mode":"large"}`), WithMaxOutputChars(testOutputCap))
	require.ErrorIs(t, err, errors.ErrMCPResponseInvalid)
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, "too_large", app.Details["reason"])
}

func TestCallTimeoutAndInputObject(t *testing.T) {
	ts := testServer(t, TransportStreamableHTTP)
	cfg := testConfig()
	cfg.ToolTimeout = 30 * time.Millisecond
	s, err := NewDialer(ts.Client(), cfg, nil).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
	require.NoError(t, err)
	defer s.Close()
	for _, input := range []string{`null`, `[]`, `"text"`, `{}`, `{} {}`, `{`} {
		_, err = s.CallTool(t.Context(), "read", json.RawMessage(input), WithMaxOutputChars(testOutputCap))
		if input == `{}` {
			require.NoError(t, err)
		} else {
			require.ErrorIs(t, err, errors.ErrValidationFailed)
		}
	}
	start := time.Now()
	_, err = s.CallTool(t.Context(), "read", json.RawMessage(`{"mode":"slow"}`), WithMaxOutputChars(testOutputCap))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	require.Less(t, time.Since(start), time.Second)
}

func TestDefaultGuard(t *testing.T) {
	ts := testServer(t, TransportStreamableHTTP)
	_, err := NewDialer(nil, testConfig(), nil).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
	require.ErrorIs(t, err, errors.ErrMCPDestinationRejected)
	for _, endpoint := range []string{"file:///private", "https://user:secret@example.com/mcp", "http://169.254.169.254/mcp"} {
		_, err = NewDialer(nil, testConfig(), nil).Connect(t.Context(), testEndpoint(endpoint, TransportStreamableHTTP))
		require.ErrorIs(t, err, errors.ErrMCPDestinationRejected)
	}
}

const testOutputCap = 4096

func TestCallToolRequiresAnExplicitOutputCapAndAppliesIt(t *testing.T) {
	for _, tr := range []Transport{TransportStreamableHTTP, TransportSSE} {
		t.Run(string(tr), func(t *testing.T) {
			ts := testServer(t, tr)
			s, err := NewDialer(ts.Client(), testConfig(), nil).Connect(t.Context(), testEndpoint(ts.URL, tr))
			require.NoError(t, err)
			defer s.Close()
			_, err = s.CallTool(t.Context(), "read", json.RawMessage(`{}`))
			require.ErrorIs(t, err, errors.ErrValidationFailed)
			result, err := s.CallTool(t.Context(), "read", json.RawMessage(`{"mode":"large"}`), WithMaxOutputChars(10))
			require.NoError(t, err)
			require.Equal(t, "<tool_output>\n"+strings.Repeat("x", 10)+"\n</tool_output>", result.ModelText)
		})
	}
}
