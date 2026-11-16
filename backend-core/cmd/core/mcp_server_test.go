package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

func TestMCPEngine_NilWhenDisabled(t *testing.T) {
	rt := &coreRuntime{cfg: config.Config{}}
	require.Nil(t, rt.mcpEngine(ServiceContainer{}))
}

func TestMCPListener_MountsOnlyTheEndpointAndSetsTheAgentID(t *testing.T) {
	var gotAgent, gotMethod string
	engine := httpx.NewRouter(nil)
	registerMCPListenerRoutes(engine, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAgent, gotMethod = r.PathValue("agentId"), r.Method
		w.WriteHeader(http.StatusNoContent)
	}), nil)

	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodDelete} {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(method, "/mcp/v1/agents/7d8f1c52-0000-4000-8000-000000000001", nil))
		require.Equal(t, http.StatusNoContent, rec.Code, method)
		require.Equal(t, "7d8f1c52-0000-4000-8000-000000000001", gotAgent, "the verifier reads the Agent from the path value")
		require.Equal(t, method, gotMethod)
	}
	cookie := map[string]string{"Cookie": "thomas_session=operator-cookie", "X-CSRF-Token": "x"}
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/orgs/org-a/agents", "/api/v1/orgs/org-a/chat", "/healthz", "/readyz", "/widget/loader.js", "/mcp/v1/agents"} {
		code, body := widgetStatus(engine, http.MethodPost, path, cookie)
		require.Equal(t, http.StatusNotFound, code, path)
		require.Contains(t, body, `"NOT_FOUND"`)
	}
}

// The MCP listener faces outside clients: it never adopts a client's X-Request-Id, even a well-formed one.
func TestMCPListener_AlwaysAssignsItsOwnRequestID(t *testing.T) {
	const clientID = "req_00000000-0000-4000-8000-0000000000aa"
	rt := newTestMCPRuntime(t)
	var inContext string
	engine := rt.mcpRouter()
	registerMCPListenerRoutes(engine, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inContext = requestid.FromContext(r.Context())
		w.WriteHeader(http.StatusNoContent)
	}), nil)

	req := httptest.NewRequest(http.MethodPost, "/mcp/v1/agents/7d8f1c52-0000-4000-8000-000000000001", nil)
	req.Header.Set(requestid.Header, clientID)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)

	header := rec.Header().Get(requestid.Header)
	require.True(t, requestid.IsValid(header))
	require.NotEqual(t, clientID, header, "the response header is a fresh id")
	require.Equal(t, header, inContext, "the request context carries the same fresh id a tool result would quote")
}

func newTestMCPRuntime(t *testing.T) *coreRuntime {
	t.Helper()
	return &coreRuntime{cfg: config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), metrics: metrics.New(nil, nil)}
}

func TestToolLimiter_BuiltForMCPEvenWhenTheWidgetIsOff(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = client.Close() })
	const widgetKey, mcpKey = "widget-key-0123456789abcdef012345", "mcp-key-0123456789abcdef0123456789"
	cases := map[string]struct {
		cfg     config.Config
		wantKey string
		wantNil bool
	}{
		"widget only":            {cfg: config.Config{Widget: config.WidgetConfig{Enabled: true, LimiterKey: widgetKey}}, wantKey: widgetKey},
		"mcp only":               {cfg: config.Config{MCPServer: config.MCPServerConfig{Enabled: true, LimiterKey: mcpKey}}, wantKey: mcpKey},
		"both: the widget's key": {cfg: config.Config{Widget: config.WidgetConfig{Enabled: true, LimiterKey: widgetKey}, MCPServer: config.MCPServerConfig{Enabled: true, LimiterKey: mcpKey}}, wantKey: widgetKey},
		"neither":                {cfg: config.Config{}, wantNil: true},
	}
	for name, c := range cases {
		rt := &coreRuntime{cfg: c.cfg}
		limiter := rt.newToolLimiter(client)
		if c.wantNil {
			require.Nil(t, limiter, name)
			continue
		}
		require.NotNil(t, limiter, name)
		require.Equal(t, c.wantKey, rt.toolLimiterKey(), name)
	}
	require.Nil(t, (&coreRuntime{cfg: cases["mcp only"].cfg}).newToolLimiter(nil), "no Redis, no limiter")
}
