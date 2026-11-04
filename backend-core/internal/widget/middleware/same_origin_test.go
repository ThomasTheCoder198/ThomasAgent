package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const widgetOrigin = "http://localhost:8085"

func TestSameOrigin(t *testing.T) {
	router := httpx.NewRouter(nil)
	router.POST("/public/v1/x", SameOrigin(widgetOrigin), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	cases := []struct {
		name    string
		headers map[string]string
		allowed bool
	}{
		{"no browser headers (curl, server)", nil, true},
		{"fetch same-origin", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": widgetOrigin}, true},
		{"same-origin without origin", map[string]string{"Sec-Fetch-Site": "same-origin"}, true},
		{"cross-site fetch", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "http://127.0.0.1:8300"}, false},
		{"same-site fetch", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://localhost:3000"}, false},
		{"user navigation", map[string]string{"Sec-Fetch-Site": "none"}, false},
		{"origin equals widget origin", map[string]string{"Origin": widgetOrigin}, true},
		{"origin of the host page", map[string]string{"Origin": "http://127.0.0.1:8300"}, false},
		{"opaque origin", map[string]string{"Origin": "null"}, false},
		{"origin differs in case only", map[string]string{"Origin": "HTTP://LOCALHOST:8085"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/public/v1/x", nil)
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if c.allowed {
				require.Equal(t, http.StatusNoContent, rec.Code)
				return
			}
			require.Equal(t, http.StatusForbidden, rec.Code)
			require.Contains(t, rec.Body.String(), `"WIDGET_ORIGIN_NOT_ALLOWED"`)
			require.Empty(t, rec.Header().Get("Access-Control-Allow-Origin"), "no CORS header is ever sent")
		})
	}
}

func TestSameOrigin_NeverSendsCORSHeadersOnAnswers(t *testing.T) {
	router := httpx.NewRouter(nil)
	router.GET("/public/v1/x", SameOrigin(widgetOrigin), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	req := httptest.NewRequest(http.MethodGet, "/public/v1/x", nil)
	req.Header.Set("Origin", widgetOrigin)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	for name := range rec.Header() {
		require.NotContains(t, name, "Access-Control")
	}
}
