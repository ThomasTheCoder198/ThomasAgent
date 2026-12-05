package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	publicTestOrigin   = "http://localhost:8085"
	publicTestHost     = "http://127.0.0.1:8300"
	publicTestNotAllow = "http://127.0.0.1:8301"
	publicTestIPLimit  = 10
	publicLimiterPref  = "thomas:widget:test"
)

type widgetPublicFixture struct {
	*widgetAPIFixture
	public *gin.Engine
	redis  *redis.Client
	keyA   string
	keyB   string
	tokens widgetservice.VisitorTokens
	cfg    config.WidgetConfig
	remote string
	logs   bytes.Buffer
}

func newWidgetPublicFixture(t *testing.T) *widgetPublicFixture {
	t.Helper()
	api := newWidgetAPIFixture(t)
	f := &widgetPublicFixture{widgetAPIFixture: api, redis: startRedis(t), remote: "192.0.2.10:5555"}
	f.keyA = f.createWidget(t, "org-a", f.agentA, `"`+publicTestHost+`"`, "off")
	f.keyB = f.createWidget(t, "org-b", f.agentB, `"`+publicTestHost+`"`, "off")

	limiterKey := strings.Repeat("l", config.MinimumSecretLength)
	f.cfg = config.WidgetConfig{
		TokenKey: strings.Repeat("t", config.MinimumSecretLength), TokenIssuer: "thomas-core-widget", TokenTTL: 15 * time.Minute,
		DevHTTPHosts: []string{"localhost", "127.0.0.1"}, SessionPerIPPerMinute: publicTestIPLimit, PublicOrigin: publicTestOrigin,
	}
	f.tokens = widgetservice.NewVisitorTokens(f.cfg, time.Now, uuid.NewString)
	visitors := widgetrepository.NewVisitorRepo()
	tx := postgres.NewTransactor(f.pool)
	visitorService := widgetservice.NewVisitorService(widgetservice.VisitorServiceParams{
		DB: f.pool, Tx: tx, Widgets: widgetrepository.NewWidgetRepo(), Visitors: visitors, Audit: audit.NewWriter(),
		Stopper: noopStopper{}, Messages: convrepository.NewMessageRepo(),
	})
	service := widgetservice.NewPublicWidgetService(widgetservice.PublicWidgetServiceParams{
		DB: f.pool, Tx: tx, Widgets: widgetrepository.NewWidgetRepo(), Visitors: visitors,
		Agents: widgetAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}, Tokens: f.tokens,
		Limiter: ratelimit.NewRedisLimiter(f.redis, publicLimiterPref, []byte(limiterKey)), Eraser: visitorService,
		Metrics: metrics.New([]float64{1}, []float64{1}), Cfg: f.cfg, Random: rand.Reader, Now: time.Now,
	})
	controller := widgetcontroller.NewPublicWidgetController(service, httpx.NewClientIPResolver("", nil), testMaxBodyBytes)
	logger, err := logging.NewLogger(&f.logs, "info", "core", "test", nil)
	require.NoError(t, err)
	engine := httpx.NewRouter(nil, widgetmiddleware.LogAccess(logger))
	group := engine.Group("/public/v1/widgets/:key", widgetmiddleware.SameOrigin(publicTestOrigin))
	group.GET("/config", controller.HandleConfig)
	group.POST("/sessions", controller.HandleCreateSession)
	authed := group.Group("", widgetmiddleware.VisitorAuth(service))
	authed.PATCH("/visitor", controller.HandleSetIdentity)
	authed.DELETE("/visitor", controller.HandleEraseVisitor)
	f.public = engine
	return f
}

type noopStopper struct{}

func (noopStopper) Stop(context.Context, uuid.UUID, time.Time) error { return nil }

func (f *widgetPublicFixture) createWidget(t *testing.T, org string, agent uuid.UUID, origins, identity string) string {
	t.Helper()
	body := `{"enabled":true,"allowedOrigins":[` + origins + `],"citationVisibility":"snippet","identityForm":"` + identity + `","greeting":"Xin chào","locale":"vi"}`
	res := send(f.router, http.MethodPut, widgetPathFor(org, agent, ""), body, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return dataOf(t, res)["publicKey"].(string)
}

func (f *widgetPublicFixture) do(method, key, suffix, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "/public/v1/widgets/"+key+suffix, strings.NewReader(body))
	request.RemoteAddr = f.remote
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	f.public.ServeHTTP(response, request)
	return response
}

func (f *widgetPublicFixture) session(t *testing.T, key, origin string, extra string) map[string]any {
	t.Helper()
	res := f.do(http.MethodPost, key, "/sessions", `{"parentOrigin":"`+origin+`"`+extra+`}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return dataOf(t, res)
}

func bearer(session map[string]any) map[string]string {
	return map[string]string{"Authorization": "Bearer " + session["token"].(string)}
}

func (f *widgetPublicFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func TestWidgetPublic_ConfigIsTheVisitorSubset(t *testing.T) {
	f := newWidgetPublicFixture(t)
	res := f.do(http.MethodGet, f.keyA, "/config", "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, map[string]any{"agentName": "A", "greeting": "Xin chào", "accentColor": nil, "locale": "vi",
		"identityForm": "off", "citationVisibility": "snippet"}, dataOf(t, res))
	require.Equal(t, http.StatusNotFound, f.do(http.MethodGet, "wk_000000000000000000000000", "/config", "", nil).Code)
	for name := range res.Header() {
		require.NotContains(t, name, "Access-Control")
	}
}

func TestWidgetPublic_AccessLogsIdentifyResolvedWidgetsWithoutSecrets(t *testing.T) {
	f := newWidgetPublicFixture(t)
	s := f.session(t, f.keyA, publicTestHost, "")
	require.Equal(t, http.StatusOK, f.do(http.MethodGet, f.keyA, "/config", "", nil).Code)
	require.Equal(t, http.StatusForbidden, f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestNotAllow+`"}`, nil).Code)
	require.Equal(t, http.StatusNoContent, f.do(http.MethodPatch, f.keyA, "/visitor", `{"name":"Private Person","email":"private@example.com"}`, bearer(s)).Code)
	require.Equal(t, http.StatusNoContent, f.do(http.MethodDelete, f.keyA, "/visitor", "", bearer(s)).Code)
	var widgetID string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT id::text FROM widgets WHERE public_key=$1`, f.keyA).Scan(&widgetID))
	lines := strings.Split(strings.TrimSpace(f.logs.String()), "\n")
	require.Len(t, lines, 5, "one access log per request")
	for _, line := range lines {
		var event map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &event))
		require.Equal(t, widgetID, event["widget_id"])
		require.NotEmpty(t, event["request_id"])
		require.Contains(t, event, "duration_ms")
		require.Contains(t, event["route"], "{key}")
	}
	for _, secret := range []string{s["token"].(string), s["credential"].(string), "Private Person", "private@example.com", "192.0.2.10", f.keyA} {
		require.NotContains(t, f.logs.String(), secret)
	}
}

func TestWidgetPublic_DisabledAndDeletedWidgetsAreIndistinguishableFromUnknown(t *testing.T) {
	f := newWidgetPublicFixture(t)
	body := `{"enabled":false,"allowedOrigins":["` + publicTestHost + `"],"citationVisibility":"snippet","identityForm":"off","greeting":"","locale":"vi"}`
	require.Equal(t, http.StatusOK, send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA, ""), body, nil).Code)
	for _, key := range []string{f.keyA, "wk_000000000000000000000000"} {
		cfg := f.do(http.MethodGet, key, "/config", "", nil)
		sess := f.do(http.MethodPost, key, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, nil)
		require.Equal(t, http.StatusNotFound, cfg.Code)
		require.Equal(t, http.StatusNotFound, sess.Code)
		require.Equal(t, errorOf(t, cfg)["message"], errorOf(t, sess)["message"])
	}
}

func TestWidgetPublic_NewVisitorThenResumeThenWrongCredential(t *testing.T) {
	f := newWidgetPublicFixture(t)
	first := f.session(t, f.keyA, publicTestHost, "")
	visitorID, credential := first["visitorId"].(string), first["credential"].(string)
	require.Regexp(t, `^vis_[0-9A-Za-z]{22}$`, visitorID)
	require.NotEmpty(t, credential)
	require.Equal(t, false, first["requiresIdentity"])

	claims, err := f.tokens.Verify(first["token"].(string))
	require.NoError(t, err)
	require.Equal(t, "org-a", claims.TenantID)
	require.Equal(t, visitorID, claims.VisitorID)
	require.Equal(t, publicTestHost, claims.ParentOrigin)

	var stored []byte
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT credential_hash FROM widget_visitors WHERE id = $1`, visitorID).Scan(&stored))
	require.Len(t, stored, 32, "a SHA-256, never the credential")
	require.NotContains(t, string(stored), credential)

	again := f.session(t, f.keyA, publicTestHost, `,"visitorId":"`+visitorID+`","credential":"`+credential+`"`)
	require.Equal(t, visitorID, again["visitorId"])
	require.NotContains(t, again, "credential")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM widget_visitors`))

	for _, extra := range []string{`,"visitorId":"` + visitorID + `","credential":"wrong"`, `,"visitorId":"vis_zzzzzzzzzzzzzzzzzzzzzz","credential":"` + credential + `"`} {
		res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"`+extra+`}`, nil)
		require.Equal(t, http.StatusUnauthorized, res.Code)
		require.Equal(t, "VISITOR_TOKEN_INVALID", errorOf(t, res)["code"])
	}
}

func TestWidgetPublic_OriginNotAllowedIs403AndCreatesNothing(t *testing.T) {
	f := newWidgetPublicFixture(t)
	for _, origin := range []string{publicTestNotAllow, "null", "javascript:x"} {
		res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+origin+`"}`, nil)
		require.Equal(t, http.StatusForbidden, res.Code, origin)
		require.Equal(t, "WIDGET_ORIGIN_NOT_ALLOWED", errorOf(t, res)["code"])
	}
	require.Zero(t, f.count(t, `SELECT count(*) FROM widget_visitors`))
}

func TestWidgetPublic_CrossSiteCallsAreRefusedBeforeAnythingElse(t *testing.T) {
	f := newWidgetPublicFixture(t)
	for _, headers := range []map[string]string{
		{"Sec-Fetch-Site": "cross-site", "Origin": publicTestHost},
		{"Origin": publicTestHost},
	} {
		res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, headers)
		require.Equal(t, http.StatusForbidden, res.Code)
		require.Equal(t, "WIDGET_ORIGIN_NOT_ALLOWED", errorOf(t, res)["code"])
	}
	res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": publicTestOrigin})
	require.Equal(t, http.StatusOK, res.Code)
}

func TestWidgetPublic_SessionRateLimitPerIP(t *testing.T) {
	f := newWidgetPublicFixture(t)
	for range publicTestIPLimit {
		f.session(t, f.keyA, publicTestHost, "")
	}
	res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, nil)
	require.Equal(t, http.StatusTooManyRequests, res.Code)
	require.Equal(t, "RATE_LIMITED", errorOf(t, res)["code"])
	details := errorOf(t, res)["details"].(map[string]any)
	require.Positive(t, details["retryAfterSeconds"])
	require.NotEmpty(t, res.Header().Get("Retry-After"))
	require.Equal(t, publicTestIPLimit, f.count(t, `SELECT count(*) FROM widget_visitors`), "the refused call created no visitor")

	f.remote = "192.0.2.77:1"
	require.Equal(t, http.StatusOK, f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, nil).Code, "another IP has its own budget")

	keys, err := f.redis.Keys(context.Background(), publicLimiterPref+"*").Result()
	require.NoError(t, err)
	require.NotEmpty(t, keys)
	for _, key := range keys {
		require.NotContains(t, key, "192.0.2", "limiter keys hold only a keyed hash of the IP")
	}
}

func TestWidgetPublic_RedisFailureReturns429WithoutCreatingVisitor(t *testing.T) {
	f := newWidgetPublicFixture(t)
	// Deny scripts on this test's isolated Redis so the real limiter receives a Redis error.
	require.NoError(t, f.redis.Do(t.Context(), "ACL", "SETUSER", "default", "-eval", "-evalsha").Err())
	res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, nil)
	require.Equal(t, http.StatusTooManyRequests, res.Code, res.Body.String())
	require.Equal(t, "RATE_LIMITED", errorOf(t, res)["code"])
	require.Equal(t, "60", res.Header().Get("Retry-After"))
	require.EqualValues(t, 60, errorOf(t, res)["details"].(map[string]any)["retryAfterSeconds"])
	require.Zero(t, f.count(t, `SELECT count(*) FROM widget_visitors`))
}

func TestWidgetPublic_TokenIsBoundToItsWidgetAndKey(t *testing.T) {
	f := newWidgetPublicFixture(t)
	a := f.session(t, f.keyA, publicTestHost, "")
	b := f.session(t, f.keyB, publicTestHost, "")
	require.Equal(t, "org-b", f.tenantOf(t, b["visitorId"].(string)), "the visitor belongs to the widget's own org")

	res := f.do(http.MethodPatch, f.keyB, "/visitor", `{"name":"Lan","email":"lan@example.com"}`, bearer(a))
	require.Equal(t, http.StatusUnauthorized, res.Code, "widget A's token on widget B's key")
	require.Equal(t, "VISITOR_TOKEN_INVALID", errorOf(t, res)["code"])
	res = f.do(http.MethodDelete, f.keyA, "/visitor", "", bearer(b))
	require.Equal(t, http.StatusUnauthorized, res.Code)
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM widget_visitors`), "neither call touched a visitor")

	require.Equal(t, http.StatusUnauthorized, f.do(http.MethodPatch, f.keyA, "/visitor", `{"name":"x","email":"a@b.co"}`, nil).Code)
	require.Equal(t, http.StatusUnauthorized, f.do(http.MethodPatch, f.keyA, "/visitor", `{"name":"x","email":"a@b.co"}`, map[string]string{"Authorization": "Bearer junk"}).Code)
	// A visitor can resume another widget's visitor id with that widget's key only.
	res = f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`","visitorId":"`+b["visitorId"].(string)+`","credential":"`+b["credential"].(string)+`"}`, nil)
	require.Equal(t, http.StatusUnauthorized, res.Code)
}

func (f *widgetPublicFixture) tenantOf(t *testing.T, visitorID string) string {
	t.Helper()
	var org string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT tenant_id FROM widget_visitors WHERE id = $1`, visitorID).Scan(&org))
	return org
}

func TestWidgetPublic_RotatedKeyKillsTheOldKeyForTokensAndSessions(t *testing.T) {
	f := newWidgetPublicFixture(t)
	s := f.session(t, f.keyA, publicTestHost, "")
	res := send(f.router, http.MethodPost, widgetPathFor("org-a", f.agentA, "/rotate-key"), "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	newKey := dataOf(t, res)["publicKey"].(string)

	require.Equal(t, http.StatusUnauthorized, f.do(http.MethodPatch, f.keyA, "/visitor", `{"name":"x","email":"a@b.co"}`, bearer(s)).Code)
	require.Equal(t, http.StatusNotFound, f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`"}`, nil).Code)
	require.Equal(t, http.StatusNoContent, f.do(http.MethodPatch, newKey, "/visitor", `{"name":"x","email":"a@b.co"}`, bearer(s)).Code)
}

func TestWidgetPublic_IdentityRequiredFlow(t *testing.T) {
	f := newWidgetPublicFixture(t)
	key := f.createWidget(t, "org-a", f.agentA2, `"`+publicTestHost+`"`, "required")
	first := f.session(t, key, publicTestHost, "")
	require.Equal(t, true, first["requiresIdentity"])

	for _, body := range []string{`{"name":"","email":"lan@example.com"}`, `{"name":"Lan","email":"nope"}`, `{"name":"Lan"}`} {
		res := f.do(http.MethodPatch, key, "/visitor", body, bearer(first))
		require.Equal(t, http.StatusBadRequest, res.Code, body)
	}
	res := f.do(http.MethodPatch, key, "/visitor", `{"name":" Lan Anh ","email":"lan@example.com"}`, bearer(first))
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	var name, email string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT name, email FROM widget_visitors WHERE id = $1`, first["visitorId"]).Scan(&name, &email))
	require.Equal(t, "Lan Anh", name)
	require.Equal(t, "lan@example.com", email)

	again := f.session(t, key, publicTestHost, `,"visitorId":"`+first["visitorId"].(string)+`","credential":"`+first["credential"].(string)+`"`)
	require.Equal(t, false, again["requiresIdentity"])
}

func TestWidgetPublic_VisitorSelfEraseDeletesRowsAndAuditsOnlyAHash(t *testing.T) {
	f := newWidgetPublicFixture(t)
	s := f.session(t, f.keyA, publicTestHost, "")
	visitorID := s["visitorId"].(string)
	var widgetID uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM widgets WHERE public_key = $1`, f.keyA).Scan(&widgetID))
	_, err := f.pool.Exec(context.Background(), `INSERT INTO conversations (id, tenant_id, agent_id, channel, widget_id, visitor_id) VALUES ($1, 'org-a', $2, 'widget', $3, $4)`,
		uuid.New(), f.agentA, widgetID, visitorID)
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), `INSERT INTO llm_usage (call_key, tenant_id, provider, model_ref, role, cost_usd, cost_source, outcome, widget_id, visitor_id)
		VALUES ($1, 'org-a', 'openrouter', 'm', 'chat.default', 0.01, 'provider', 'success', $2, $3)`, uuid.NewString(), widgetID, visitorID)
	require.NoError(t, err)

	res := f.do(http.MethodDelete, f.keyA, "/visitor", "", bearer(s))
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	require.Zero(t, f.count(t, `SELECT count(*) FROM widget_visitors WHERE id = $1`, visitorID))
	require.Zero(t, f.count(t, `SELECT count(*) FROM conversations WHERE visitor_id = $1`, visitorID))
	require.Zero(t, f.count(t, `SELECT count(*) FROM llm_usage WHERE visitor_id = $1`, visitorID))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM llm_usage WHERE widget_id = $1 AND visitor_id IS NULL`, widgetID), "the cost row stays")
	var actor, meta string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT actor, metadata::text FROM audit_events WHERE action = 'widget.visitor.erased'`).Scan(&actor, &meta))
	require.Equal(t, "visitor", actor)
	require.NotContains(t, meta, visitorID)
	require.Contains(t, meta, `"actor": "visitor"`)
	require.Equal(t, http.StatusNotFound, f.do(http.MethodDelete, f.keyA, "/visitor", "", bearer(s)).Code, "the token outlives the visitor, the row does not")
}

func (f *widgetPublicFixture) sid(t *testing.T, session map[string]any) uuid.UUID {
	t.Helper()
	claims, err := f.tokens.Verify(session["token"].(string))
	require.NoError(t, err)
	return claims.SessionID
}

func (f *widgetPublicFixture) widgetID(t *testing.T, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM widgets WHERE public_key = $1`, key).Scan(&id))
	return id
}

func (f *widgetPublicFixture) insertConversation(t *testing.T, widgetID uuid.UUID, visitorID string, session any) {
	t.Helper()
	_, err := f.pool.Exec(context.Background(), `INSERT INTO conversations (id, tenant_id, agent_id, channel, widget_id, visitor_id, widget_session_id) VALUES ($1, 'org-a', $2, 'widget', $3, $4, $5)`,
		uuid.New(), f.agentA, widgetID, visitorID, session)
	require.NoError(t, err)
}

func TestWidgetSessions_MissingPageSessionIDMintsFreshSid(t *testing.T) {
	f := newWidgetPublicFixture(t)
	first := f.session(t, f.keyA, publicTestHost, "")
	second := f.session(t, f.keyA, publicTestHost, "")
	require.NotEqual(t, uuid.Nil, f.sid(t, first))
	require.NotEqual(t, f.sid(t, first), f.sid(t, second), "a frame cached from before the change starts blank every time")
}

func TestWidgetSessions_InvalidPageSessionIDRejected(t *testing.T) {
	f := newWidgetPublicFixture(t)
	for _, bad := range []string{"not-a-uuid", uuid.Nil.String(), "12345"} {
		res := f.do(http.MethodPost, f.keyA, "/sessions", `{"parentOrigin":"`+publicTestHost+`","pageSessionId":"`+bad+`"}`, nil)
		require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
		require.Equal(t, "VALIDATION_FAILED", errorOf(t, res)["code"])
		require.Contains(t, res.Body.String(), "pageSessionId")
	}
	require.Zero(t, f.count(t, `SELECT count(*) FROM widget_visitors`), "a refused request creates nothing")
}

func TestWidgetPublic_RefreshKeepsSid(t *testing.T) {
	f := newWidgetPublicFixture(t)
	page := uuid.NewString()
	first := f.session(t, f.keyA, publicTestHost, `,"pageSessionId":"`+page+`"`)
	identity := `,"visitorId":"` + first["visitorId"].(string) + `","credential":"` + first["credential"].(string) + `"`
	refreshed := f.session(t, f.keyA, publicTestHost, identity+`,"pageSessionId":"`+page+`"`)
	require.Equal(t, page, f.sid(t, first).String())
	require.Equal(t, f.sid(t, first), f.sid(t, refreshed), "a token refresh in the same page keeps its conversation")
	reload := f.session(t, f.keyA, publicTestHost, identity+`,"pageSessionId":"`+uuid.NewString()+`"`)
	require.Equal(t, first["visitorId"], reload["visitorId"], "the visitor identity survives a reload")
	require.NotEqual(t, f.sid(t, first), f.sid(t, reload))
}

func TestWidgetErase_StillErasesAllVisitorData(t *testing.T) {
	f := newWidgetPublicFixture(t)
	page := uuid.New()
	s := f.session(t, f.keyA, publicTestHost, `,"pageSessionId":"`+page.String()+`"`)
	visitorID := s["visitorId"].(string)
	widgetID := f.widgetID(t, f.keyA)
	for _, session := range []any{page, uuid.New(), nil} {
		f.insertConversation(t, widgetID, visitorID, session)
	}
	res := f.do(http.MethodDelete, f.keyA, "/visitor", "", bearer(s))
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	require.Zero(t, f.count(t, `SELECT count(*) FROM conversations WHERE visitor_id = $1`, visitorID), "every session's rows go, old ones included")
	require.Zero(t, f.count(t, `SELECT count(*) FROM widget_visitors WHERE id = $1`, visitorID))
}

func TestWidgetVisitors_OperatorStillSeesAll(t *testing.T) {
	f := newWidgetPublicFixture(t)
	s := f.session(t, f.keyA, publicTestHost, "")
	visitorID := s["visitorId"].(string)
	widgetID := f.widgetID(t, f.keyA)
	for _, session := range []any{uuid.New(), uuid.New(), nil} {
		f.insertConversation(t, widgetID, visitorID, session)
	}
	get := func(path string) *httptest.ResponseRecorder { return send(f.router, http.MethodGet, path, "", nil) }
	rows := walkCollection(t, get, widgetPathFor("org-a", f.agentA, "")+"/visitors/"+visitorID+"/conversations")
	require.Len(t, rows, 3, "the operator ignores sid, legacy rows included")
}
