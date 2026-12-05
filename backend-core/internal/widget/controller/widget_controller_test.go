package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type stubService struct {
	view    model.WidgetView
	removed int
	err     error
	gotIn   model.WidgetInput
	gotID   uuid.UUID
}

func (s *stubService) Get(_ context.Context, id uuid.UUID) (model.WidgetView, error) {
	s.gotID = id
	return s.view, s.err
}

func (s *stubService) Put(_ context.Context, id uuid.UUID, in model.WidgetInput) (model.WidgetView, error) {
	s.gotID, s.gotIn = id, in
	return s.view, s.err
}

func (s *stubService) RotateKey(_ context.Context, id uuid.UUID) (model.WidgetView, error) {
	s.gotID = id
	return s.view, s.err
}

func (s *stubService) Delete(_ context.Context, id uuid.UUID) (int, error) {
	s.gotID = id
	return s.removed, s.err
}

const widgetPath = "/api/v1/orgs/org-a/agents/"

// newRouter acts as the platform admin, who RequireMember gives a principal on every org route.
func newRouter(svc *stubService) *gin.Engine {
	return newRouterAs(svc, adminPrincipal())
}

func adminPrincipal() membermodel.Principal {
	return membermodel.Principal{UserID: uuid.New(), Kind: authmodel.KindPlatformAdmin}
}

func newRouterAs(svc *stubService, who membermodel.Principal) *gin.Engine {
	router := httpx.NewRouter(nil)
	router.Use(func(ctx *gin.Context) {
		ctx.Request = ctx.Request.WithContext(membermiddleware.WithPrincipal(ctx.Request.Context(), who))
		ctx.Next()
	})
	c := NewWidgetController(svc, 1<<10)
	router.GET("/api/v1/orgs/:orgId/agents/:agentId/widget", c.HandleGetWidget)
	router.PUT("/api/v1/orgs/:orgId/agents/:agentId/widget", c.HandlePutWidget)
	router.DELETE("/api/v1/orgs/:orgId/agents/:agentId/widget", c.HandleDeleteWidget)
	router.POST("/api/v1/orgs/:orgId/agents/:agentId/widget/rotate-key", c.HandleRotateKey)
	return router
}

func do(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func sampleView() model.WidgetView {
	cap := 1.5
	return model.WidgetView{EmbedSnippet: "<script/>", TodaySpendUSD: 0.25, Widget: model.Widget{
		ID: uuid.New(), AgentID: uuid.New(), PublicKey: "wk_000000000000000000000000", Enabled: true, AllowedOrigins: nil,
		CitationVisibility: model.CitationSnippet, IdentityForm: model.IdentityOff, Greeting: "Chào", Locale: "vi", DailyUSD: &cap,
		RetentionDays: 90, CreatedAt: time.Unix(1, 0).UTC(), UpdatedAt: time.Unix(2, 0).UTC()}}
}

func data(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body struct {
		Data  map[string]any `json:"data"`
		Error map[string]any `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	if body.Error != nil {
		return body.Error
	}
	return body.Data
}

func TestGet_RendersTheDTO(t *testing.T) {
	svc := &stubService{view: sampleView()}
	agent := uuid.New()
	rec := do(newRouter(svc), http.MethodGet, widgetPath+agent.String()+"/widget", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := data(t, rec)
	require.Equal(t, agent, svc.gotID)
	require.Equal(t, "wk_000000000000000000000000", got["publicKey"])
	require.Equal(t, "<script/>", got["embedSnippet"])
	require.InDelta(t, 0.25, got["todaySpendUsd"], 1e-9)
	require.Equal(t, []any{}, got["allowedOrigins"], "an empty allowlist is [], never null")
	require.Nil(t, got["visitorDailyUsd"])
	require.InDelta(t, 1.5, got["dailyUsd"], 1e-9)
}

func TestGet_NoWidgetIs404(t *testing.T) {
	rec := do(newRouter(&stubService{err: errors.ErrWidgetNotFound}), http.MethodGet, widgetPath+uuid.NewString()+"/widget", "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "WIDGET_NOT_FOUND", data(t, rec)["code"])
}

func TestMalformedAgentID(t *testing.T) {
	router := newRouter(&stubService{})
	require.Equal(t, "WIDGET_NOT_FOUND", data(t, do(router, http.MethodGet, widgetPath+"nope/widget", ""))["code"])
	require.Equal(t, "WIDGET_NOT_FOUND", data(t, do(router, http.MethodDelete, widgetPath+"nope/widget", ""))["code"])
	require.Equal(t, "WIDGET_NOT_FOUND", data(t, do(router, http.MethodPost, widgetPath+"nope/widget/rotate-key", ""))["code"])
	rec := do(router, http.MethodPut, widgetPath+"nope/widget", `{}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "AGENT_NOT_FOUND", data(t, rec)["code"])
}

func TestPut_PassesTheBodyAsAModelInput(t *testing.T) {
	svc := &stubService{view: sampleView()}
	body := `{"enabled":true,"allowedOrigins":["http://127.0.0.1:8300"],"citationVisibility":"viewer","identityForm":"optional",
		"greeting":"Hi","accentColor":"#aabbcc","locale":"en","dailyUsd":2.5,"retentionDays":30}`
	rec := do(newRouter(svc), http.MethodPut, widgetPath+uuid.NewString()+"/widget", body)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	in := svc.gotIn
	require.True(t, in.Enabled)
	require.Equal(t, []string{"http://127.0.0.1:8300"}, in.AllowedOrigins)
	require.Equal(t, model.CitationViewer, in.CitationVisibility)
	require.Equal(t, model.IdentityOptional, in.IdentityForm)
	require.Equal(t, "#aabbcc", *in.AccentColor)
	require.InDelta(t, 2.5, *in.DailyUSD, 1e-9)
	require.Nil(t, in.VisitorDailyUSD)
	require.Equal(t, 30, *in.RetentionDays)
}

func TestPut_RefusesUnknownFieldsAndMalformedJSON(t *testing.T) {
	router := newRouter(&stubService{view: sampleView()})
	for _, body := range []string{`{"enabled":true,"tenantId":"org-b"}`, `{`, ``} {
		rec := do(router, http.MethodPut, widgetPath+uuid.NewString()+"/widget", body)
		require.GreaterOrEqual(t, rec.Code, 400, body)
		require.Less(t, rec.Code, 500, body)
	}
}

func TestPut_ServiceErrorsKeepTheirStatus(t *testing.T) {
	svc := &stubService{err: errors.ErrWidgetOriginInvalid.WithDetails(map[string]any{"origin": 1})}
	rec := do(newRouter(svc), http.MethodPut, widgetPath+uuid.NewString()+"/widget", `{"enabled":true}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	body := data(t, rec)
	require.Equal(t, "WIDGET_ORIGIN_INVALID", body["code"])
	require.Equal(t, map[string]any{"origin": float64(1)}, body["details"])
}

func TestRotate_Returns200WithTheWidget(t *testing.T) {
	rec := do(newRouter(&stubService{view: sampleView()}), http.MethodPost, widgetPath+uuid.NewString()+"/widget/rotate-key", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "wk_000000000000000000000000", data(t, rec)["publicKey"])
}

func TestDelete_ReportsRemovedConversations(t *testing.T) {
	rec := do(newRouter(&stubService{removed: 4}), http.MethodDelete, widgetPath+uuid.NewString()+"/widget", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.InDelta(t, 4, data(t, rec)["removedConversations"], 1e-9)
}

func memberWith(t *testing.T, codes ...string) membermodel.Principal {
	t.Helper()
	set, err := permission.Normalize(codes)
	require.NoError(t, err)
	return membermodel.Principal{UserID: uuid.New(), Kind: authmodel.KindMember, Permissions: set}
}

// PUT creates or edits; the route label is widget.update, so creating a first widget needs widget.create as well.
func TestPut_CreatingAFirstWidgetNeedsWidgetCreate(t *testing.T) {
	path := widgetPath + uuid.NewString() + "/widget"

	svc := &stubService{view: sampleView(), err: errors.ErrWidgetNotFound}
	rec := do(newRouterAs(svc, memberWith(t, "widget.update")), http.MethodPut, path, `{}`)
	require.Equal(t, http.StatusForbidden, rec.Code, "no widget yet: update alone cannot create one")
	require.Equal(t, "FORBIDDEN", data(t, rec)["code"])
	require.Zero(t, svc.gotIn, "the service was not asked to write")

	svc = &stubService{view: sampleView()}
	require.Equal(t, http.StatusOK, do(newRouterAs(svc, memberWith(t, "widget.update")), http.MethodPut, path, `{}`).Code, "a widget exists: update edits it")
	svc = &stubService{view: sampleView(), err: errors.ErrWidgetNotFound}
	require.NotEqual(t, http.StatusForbidden, do(newRouterAs(svc, memberWith(t, "widget.create")), http.MethodPut, path, `{}`).Code, "create may create")
	require.NotEqual(t, http.StatusForbidden, do(newRouterAs(svc, adminPrincipal()), http.MethodPut, path, `{}`).Code, "the admin may create")
}

func TestPut_WithoutAPrincipalIsRefused(t *testing.T) {
	router := httpx.NewRouter(nil)
	router.PUT("/api/v1/orgs/:orgId/agents/:agentId/widget", NewWidgetController(&stubService{view: sampleView()}, 1<<10).HandlePutWidget)
	require.Equal(t, http.StatusForbidden, do(router, http.MethodPut, widgetPath+uuid.NewString()+"/widget", `{}`).Code)
}
