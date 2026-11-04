package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type stubPublic struct {
	config  model.PublicConfig
	session model.Session
	err     error

	gotKey     string
	gotSession model.SessionInput
	gotClaims  model.VisitorClaims
	gotName    string
	gotEmail   string
	erased     bool
}

func (s *stubPublic) FrameWidget(context.Context, string) (model.Widget, error) {
	return model.Widget{}, s.err
}

func (s *stubPublic) Config(_ context.Context, key string) (model.PublicConfig, error) {
	s.gotKey = key
	return s.config, s.err
}

func (s *stubPublic) CreateSession(_ context.Context, in model.SessionInput) (model.Session, error) {
	s.gotSession = in
	return s.session, s.err
}

func (s *stubPublic) Authenticate(context.Context, string, string) (model.VisitorClaims, error) {
	return model.VisitorClaims{}, nil
}

func (s *stubPublic) SetIdentity(_ context.Context, c model.VisitorClaims, name, email string) error {
	s.gotClaims, s.gotName, s.gotEmail = c, name, email
	return s.err
}

func (s *stubPublic) EraseSelf(_ context.Context, c model.VisitorClaims) error {
	s.gotClaims, s.erased = c, true
	return s.err
}

var visitorClaims = model.VisitorClaims{TenantID: "org-a", WidgetID: uuid.New(), AgentID: uuid.New(), VisitorID: "vis_x", ParentOrigin: "http://h"}

func publicRouter(svc *stubPublic) *gin.Engine {
	router := httpx.NewRouter(nil)
	resolver := httpx.NewClientIPResolver("X-Forwarded-For", []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")})
	c := NewPublicWidgetController(svc, resolver, 1<<10)
	router.GET("/public/v1/widgets/:key/config", c.HandleConfig)
	router.POST("/public/v1/widgets/:key/sessions", c.HandleCreateSession)
	withClaims := func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(middleware.WithClaims(ctx.Request.Context(), visitorClaims))
	}
	router.PATCH("/public/v1/widgets/:key/visitor", withClaims, c.HandleSetIdentity)
	router.DELETE("/public/v1/widgets/:key/visitor", withClaims, c.HandleEraseVisitor)
	return router
}

func call(router http.Handler, method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "10.1.2.3:4444"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func payload(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out struct{ Data map[string]any }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return out.Data
}

func TestPublicConfig_ReturnsOnlyTheVisitorSubset(t *testing.T) {
	accent := "#112233"
	svc := &stubPublic{config: model.PublicConfig{AgentName: "Trợ lý", Greeting: "Xin chào", AccentColor: &accent, Locale: "vi",
		IdentityForm: model.IdentityOptional, CitationVisibility: model.CitationViewer}}
	rec := call(publicRouter(svc), http.MethodGet, "/public/v1/widgets/wk_x/config", "", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "wk_x", svc.gotKey)
	require.Equal(t, map[string]any{"agentName": "Trợ lý", "greeting": "Xin chào", "accentColor": "#112233", "locale": "vi",
		"identityForm": "optional", "citationVisibility": "viewer"}, payload(t, rec))
}

func TestPublicConfig_UnknownKeyIs404(t *testing.T) {
	rec := call(publicRouter(&stubPublic{err: errors.ErrWidgetNotFound}), http.MethodGet, "/public/v1/widgets/wk_x/config", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Contains(t, rec.Body.String(), "WIDGET_NOT_FOUND")
}

func TestCreateSession_PassesTheBodyKeyAndResolvedIP(t *testing.T) {
	expires := time.Date(2026, 11, 4, 10, 15, 0, 0, time.UTC)
	svc := &stubPublic{session: model.Session{VisitorID: "vis_x", Credential: "cred", Token: "t.o.k", ExpiresAt: expires, RequiresIdentity: true}}
	rec := call(publicRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/sessions",
		`{"parentOrigin":"http://127.0.0.1:8300","visitorId":"vis_old","credential":"c"}`, map[string]string{"X-Forwarded-For": "198.51.100.7"})
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, model.SessionInput{Key: "wk_x", ClientIP: "198.51.100.7", ParentOrigin: "http://127.0.0.1:8300", VisitorID: "vis_old", Credential: "c"}, svc.gotSession)
	require.Equal(t, map[string]any{"visitorId": "vis_x", "credential": "cred", "token": "t.o.k", "expiresAt": "2026-11-04T10:15:00Z", "requiresIdentity": true}, payload(t, rec))
}

func TestCreateSession_ResumedSessionHasNoCredentialField(t *testing.T) {
	svc := &stubPublic{session: model.Session{VisitorID: "vis_x", Token: "t", ExpiresAt: time.Now()}}
	rec := call(publicRouter(svc), http.MethodPost, "/public/v1/widgets/wk_x/sessions", `{"parentOrigin":"http://h"}`, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NotContains(t, payload(t, rec), "credential")
}

func TestCreateSession_BadBodies(t *testing.T) {
	router := publicRouter(&stubPublic{})
	rec := call(router, http.MethodPost, "/public/v1/widgets/wk_x/sessions", `{"parentOrigin":"x","extra":1}`, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	rec = call(router, http.MethodPost, "/public/v1/widgets/wk_x/sessions", `{`, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	req := httptest.NewRequest(http.MethodPost, "/public/v1/widgets/wk_x/sessions", strings.NewReader("parentOrigin=x"))
	req.Header.Set("Content-Type", "text/plain")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	require.Equal(t, http.StatusUnsupportedMediaType, out.Code)
}

func TestCreateSession_ErrorsKeepTheirStatusAndRateLimitsSetRetryAfter(t *testing.T) {
	for code, err := range map[int]error{
		http.StatusForbidden:    errors.ErrWidgetOriginNotAllowed,
		http.StatusUnauthorized: errors.ErrVisitorTokenInvalid,
		http.StatusNotFound:     errors.ErrWidgetNotFound,
	} {
		rec := call(publicRouter(&stubPublic{err: err}), http.MethodPost, "/public/v1/widgets/wk_x/sessions", `{"parentOrigin":"x"}`, nil)
		require.Equal(t, code, rec.Code)
	}
	limited := errors.ErrRateLimited.WithDetails(map[string]any{"retryAfterSeconds": int64(17)})
	rec := call(publicRouter(&stubPublic{err: limited}), http.MethodPost, "/public/v1/widgets/wk_x/sessions", `{"parentOrigin":"x"}`, nil)
	require.Equal(t, http.StatusTooManyRequests, rec.Code)
	require.Equal(t, "17", rec.Header().Get("Retry-After"))
	var out struct {
		Error struct{ Details map[string]any }
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	require.EqualValues(t, 17, out.Error.Details["retryAfterSeconds"])
}

func TestSetIdentity_UsesTheClaimsNotTheBody(t *testing.T) {
	svc := &stubPublic{}
	rec := call(publicRouter(svc), http.MethodPatch, "/public/v1/widgets/wk_x/visitor", `{"name":"Lan","email":"lan@example.com"}`, nil)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, visitorClaims, svc.gotClaims)
	require.Equal(t, "Lan", svc.gotName)
	require.Equal(t, "lan@example.com", svc.gotEmail)
	require.Empty(t, rec.Body.String())

	rec = call(publicRouter(svc), http.MethodPatch, "/public/v1/widgets/wk_x/visitor", `{"name":"Lan","email":"x","visitorId":"vis_evil"}`, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code, "a client cannot name another visitor")
	rec = call(publicRouter(&stubPublic{err: errors.FieldError("email", errors.FieldCodeInvalid)}), http.MethodPatch, "/public/v1/widgets/wk_x/visitor", `{"name":"Lan","email":"x"}`, nil)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestEraseVisitor_Is204(t *testing.T) {
	svc := &stubPublic{}
	rec := call(publicRouter(svc), http.MethodDelete, "/public/v1/widgets/wk_x/visitor", "", nil)
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.True(t, svc.erased)
	require.Equal(t, visitorClaims, svc.gotClaims)
	rec = call(publicRouter(&stubPublic{err: errors.ErrVisitorNotFound}), http.MethodDelete, "/public/v1/widgets/wk_x/visitor", "", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
}
