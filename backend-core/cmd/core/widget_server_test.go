package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const widgetTestOrigin = "http://localhost:8085"

func widgetTestEngine() http.Handler {
	engine := httpx.NewRouter(nil)
	registerWidgetListenerRoutes(engine, testControllers(), widgetListenerDeps{requestTimeout: time.Second, publicOrigin: widgetTestOrigin})
	return engine
}

func widgetStatus(handler http.Handler, method, path string, headers map[string]string) (int, string) {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestWidgetListener_MountsNoSessionOrAPIRoute(t *testing.T) {
	handler := widgetTestEngine()
	cookie := map[string]string{"Cookie": "thomas_session=operator-cookie", "X-CSRF-Token": "x"}
	for _, path := range []string{"/api/v1/auth/me", "/api/v1/orgs", "/api/v1/orgs/org-a/agents", "/api/v1/orgs/org-a/chat", "/healthz", "/readyz", "/.well-known/jwks.json"} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			code, body := widgetStatus(handler, method, path, cookie)
			require.Equal(t, http.StatusNotFound, code, method+" "+path)
			require.Contains(t, body, `"NOT_FOUND"`)
		}
	}
}

func TestMainListener_MountsNoPublicWidgetRoute(t *testing.T) {
	engine := httpx.NewRouter(nil)
	registerRoutes(engine, testControllers(), middlewares{requestTimeout: time.Second})
	for _, path := range []string{"/public/v1/widgets/wk_000000000000000000000000/config", "/public/v1/widgets/wk_000000000000000000000000/sessions", "/widget/loader.js", "/widget/v1/frames/wk_x"} {
		code, _ := widgetStatus(engine, http.MethodGet, path, nil)
		require.Equal(t, http.StatusNotFound, code, path)
		code, _ = widgetStatus(engine, http.MethodPost, path, nil)
		require.Contains(t, []int{http.StatusNotFound, http.StatusMethodNotAllowed}, code, path)
	}
}

func TestWidgetListener_PublicGuardsRunBeforeTheHandlers(t *testing.T) {
	handler := widgetTestEngine()
	const base = "/public/v1/widgets/wk_000000000000000000000000"
	code, body := widgetStatus(handler, http.MethodPost, base+"/sessions", map[string]string{"Sec-Fetch-Site": "cross-site"})
	require.Equal(t, http.StatusForbidden, code)
	require.Contains(t, body, "WIDGET_ORIGIN_NOT_ALLOWED")
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		code, body = widgetStatus(handler, method, base+"/visitor", nil)
		require.Equal(t, http.StatusUnauthorized, code, method)
		require.Contains(t, body, "VISITOR_TOKEN_INVALID")
	}
	code, _ = widgetStatus(handler, http.MethodPatch, base+"/visitor", map[string]string{"Sec-Fetch-Site": "cross-site", "Authorization": "Bearer x"})
	require.Equal(t, http.StatusForbidden, code, "same-origin is checked before the token")
}

func TestWidgetListener_MountsStaticRoutes(t *testing.T) {
	handler := widgetTestEngine()
	for _, path := range []string{"/widget/loader.js", "/widget/assets/frame.TEST.js"} {
		code, _ := widgetStatus(handler, http.MethodGet, path, nil)
		require.Equal(t, http.StatusServiceUnavailable, code, "placeholder assets prove the static route is mounted")
	}
}

func listenerTestRuntime(mainAddr, widgetAddr string) *coreRuntime {
	return &coreRuntime{
		cfg: config.Config{HTTPAddr: mainAddr, ShutdownTimeout: time.Second, ReadHeaderTimeout: time.Second, Widget: config.WidgetConfig{ListenAddr: widgetAddr}},
		log: slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
}

func widgetGet(t *testing.T, url string) int {
	t.Helper()
	response, err := http.Get(url) //nolint:noctx // a loopback probe in a test
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	return response.StatusCode
}

func TestServeListeners_BothServeAndBothStopWithTheContext(t *testing.T) {
	mainAddr, widgetAddr := freeAddr(t), freeAddr(t)
	rt := listenerTestRuntime(mainAddr, widgetAddr)
	mainEngine := httpx.NewRouter(nil)
	mainEngine.GET("/only-main", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	widgetEngine := httpx.NewRouter(nil)
	widgetEngine.GET("/only-widget", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- rt.serveListeners(ctx, mainEngine, publicListener{addr: widgetAddr, engine: widgetEngine})
	}()
	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", widgetAddr)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}, 5*time.Second, 20*time.Millisecond)

	require.Equal(t, http.StatusNoContent, widgetGet(t, "http://"+mainAddr+"/only-main"))
	require.Equal(t, http.StatusNotFound, widgetGet(t, "http://"+mainAddr+"/only-widget"))
	require.Equal(t, http.StatusNoContent, widgetGet(t, "http://"+widgetAddr+"/only-widget"))
	require.Equal(t, http.StatusNotFound, widgetGet(t, "http://"+widgetAddr+"/only-main"))

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("serveListeners did not return after the context ended")
	}
}

func TestServeListeners_AWidgetPortClashStopsTheMainListenerToo(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { require.NoError(t, taken.Close()) }()
	rt := listenerTestRuntime(freeAddr(t), taken.Addr().String())
	done := make(chan error, 1)
	go func() {
		done <- rt.serveListeners(t.Context(), httpx.NewRouter(nil), publicListener{addr: taken.Addr().String(), engine: httpx.NewRouter(nil)})
	}()
	select {
	case err := <-done:
		require.ErrorContains(t, err, "listen")
	case <-time.After(5 * time.Second):
		t.Fatal("a failed widget listener must stop core, not leave it half up")
	}
}

func TestServeListeners_WithoutAWidgetEngineOnlyTheMainListenerRuns(t *testing.T) {
	widgetAddr := freeAddr(t)
	rt := listenerTestRuntime(freeAddr(t), widgetAddr)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- rt.serveListeners(ctx, httpx.NewRouter(nil), publicListener{addr: widgetAddr}) }()
	time.Sleep(200 * time.Millisecond)
	_, err := net.DialTimeout("tcp", widgetAddr, 200*time.Millisecond)
	require.Error(t, err, "a disabled widget opens no second port")
	cancel()
	require.NoError(t, <-done)
}
