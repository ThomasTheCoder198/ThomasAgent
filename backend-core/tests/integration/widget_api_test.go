package integration

import (
	"context"
	"crypto/rand"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	widgetAPIPublicOrigin = "http://localhost:8085"
	widgetAPIDevOrigin    = "http://127.0.0.1:8300"
)

type widgetAPIFixture struct {
	router  *gin.Engine
	pool    *pgxpool.Pool
	agentA  uuid.UUID
	agentA2 uuid.UUID
	agentB  uuid.UUID
}

// widgetAgentReader is cmd/core's agentLookup: a tenant-scoped repository read.
type widgetAgentReader struct {
	pool *pgxpool.Pool
	repo agentrepository.AgentRepo
}

func (a widgetAgentReader) Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	return a.repo.GetAgent(ctx, a.pool, id)
}

func newWidgetAPIFixture(t *testing.T) *widgetAPIFixture {
	t.Helper()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	f := &widgetAPIFixture{pool: pool, agentA: seedAgent(t, pool, "org-a", "A"), agentA2: seedAgent(t, pool, "org-a", "A2"), agentB: seedAgent(t, pool, "org-b", "B")}
	service := widgetservice.NewWidgetService(widgetservice.WidgetServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), Widgets: widgetrepository.NewWidgetRepo(),
		Agents: widgetAgentReader{pool: pool, repo: agentrepository.NewAgentRepo()}, Audit: audit.NewWriter(),
		Cfg: config.WidgetConfig{PublicOrigin: widgetAPIPublicOrigin, DevHTTPHosts: []string{"localhost", "127.0.0.1"}, MaxOrigins: 3,
			MaxGreetingRunes: 40, RetentionDefault: 90 * 24 * time.Hour},
		Random: rand.Reader, Now: time.Now,
	})
	router := httpx.NewRouter(nil)
	router.Use(func(ctx *gin.Context) { // stands in for RequireOrg
		ctx.Request = ctx.Request.WithContext(tenant.WithID(ctx.Request.Context(), ctx.Param("orgId")))
		ctx.Next()
	})
	c := widgetcontroller.NewWidgetController(service, testMaxBodyBytes)
	router.GET("/api/v1/orgs/:orgId/agents/:agentId/widget", c.HandleGetWidget)
	router.PUT("/api/v1/orgs/:orgId/agents/:agentId/widget", c.HandlePutWidget)
	router.DELETE("/api/v1/orgs/:orgId/agents/:agentId/widget", c.HandleDeleteWidget)
	router.POST("/api/v1/orgs/:orgId/agents/:agentId/widget/rotate-key", c.HandleRotateKey)
	f.router = router
	return f
}

func widgetPathFor(org string, agent uuid.UUID, suffix string) string {
	return "/api/v1/orgs/" + org + "/agents/" + agent.String() + "/widget" + suffix
}

func widgetBody(origins string) string {
	return `{"enabled":true,"allowedOrigins":[` + origins + `],"citationVisibility":"snippet","identityForm":"off","greeting":"Xin chào","locale":"vi"}`
}

func (f *widgetAPIFixture) audits(t *testing.T, org string) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT action FROM audit_events WHERE tenant_id = $1 AND action LIKE 'widget.%' ORDER BY created_at`, org)
	require.NoError(t, err)
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action string
		require.NoError(t, rows.Scan(&action))
		actions = append(actions, action)
	}
	return actions
}

func TestWidgetAPI_FullCRUDAndRotation(t *testing.T) {
	f := newWidgetAPIFixture(t)
	path := widgetPathFor("org-a", f.agentA, "")

	res := send(f.router, http.MethodGet, path, "", nil)
	require.Equal(t, http.StatusNotFound, res.Code)
	require.Equal(t, "WIDGET_NOT_FOUND", errorOf(t, res)["code"])

	res = send(f.router, http.MethodPut, path, `{"enabled":true,"allowedOrigins":["http://127.0.0.1:8300","HTTP://127.0.0.1:8300","https://Shop.Example.com:443"],`+
		`"citationVisibility":"viewer","identityForm":"optional","greeting":"Xin chào","accentColor":"#0A1B2C","locale":"vi","dailyUsd":5,"visitorDailyUsd":0.5}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	created := dataOf(t, res)
	key := created["publicKey"].(string)
	require.Regexp(t, `^wk_[0-9A-Za-z]{24}$`, key)
	require.Equal(t, []any{widgetAPIDevOrigin, "https://shop.example.com"}, created["allowedOrigins"], "normalised and de-duplicated")
	require.Equal(t, "#0a1b2c", created["accentColor"])
	require.EqualValues(t, 90, created["retentionDays"], "the configured default")
	require.Equal(t, `<script async src="`+widgetAPIPublicOrigin+`/widget/loader.js" data-widget-key="`+key+`"></script>`, created["embedSnippet"])
	require.EqualValues(t, 0, created["todaySpendUsd"])
	require.EqualValues(t, 5, created["dailyUsd"])
	require.Equal(t, "viewer", created["citationVisibility"])

	res = send(f.router, http.MethodGet, path, "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, created, dataOf(t, res))

	res = send(f.router, http.MethodPut, path, `{"enabled":false,"allowedOrigins":[],"citationVisibility":"snippet","identityForm":"off","greeting":"","locale":"en","retentionDays":30}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	updated := dataOf(t, res)
	require.Equal(t, key, updated["publicKey"], "an update keeps the key")
	require.Equal(t, created["id"], updated["id"])
	require.Equal(t, false, updated["enabled"])
	require.Equal(t, []any{}, updated["allowedOrigins"])
	require.Nil(t, updated["dailyUsd"], "the PUT replaces the settings, so an omitted cap is no cap")
	require.Nil(t, updated["accentColor"])
	require.EqualValues(t, 30, updated["retentionDays"])

	res = send(f.router, http.MethodPost, path+"/rotate-key", "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	rotated := dataOf(t, res)
	require.NotEqual(t, key, rotated["publicKey"])
	require.Regexp(t, `^wk_[0-9A-Za-z]{24}$`, rotated["publicKey"])
	require.Equal(t, created["id"], rotated["id"])
	require.Contains(t, rotated["embedSnippet"], rotated["publicKey"])

	res = send(f.router, http.MethodDelete, path, "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.EqualValues(t, 0, dataOf(t, res)["removedConversations"])
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodGet, path, "", nil).Code)
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodDelete, path, "", nil).Code)
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodPost, path+"/rotate-key", "", nil).Code)

	require.Equal(t, []string{"widget.created", "widget.updated", "widget.key_rotated", "widget.deleted"}, f.audits(t, "org-a"))
}

func TestWidgetAPI_AuditRowsNameFieldsNeverContent(t *testing.T) {
	f := newWidgetAPIFixture(t)
	path := widgetPathFor("org-a", f.agentA, "")
	require.Equal(t, http.StatusOK, send(f.router, http.MethodPut, path, widgetBody(`"`+widgetAPIDevOrigin+`"`), nil).Code)
	res := send(f.router, http.MethodPut, path, strings.Replace(widgetBody(`"`+widgetAPIDevOrigin+`"`), "Xin chào", "lời chào bí mật", 1), nil)
	require.Equal(t, http.StatusOK, res.Code)
	var metadata string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata::text FROM audit_events WHERE action = 'widget.updated'`).Scan(&metadata))
	require.JSONEq(t, `{"agentId":"`+f.agentA.String()+`","changed":["greeting"]}`, metadata)
	var all int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action LIKE 'widget.%' AND (metadata::text LIKE '%bí mật%' OR metadata::text LIKE '%wk_%' OR metadata::text LIKE '%127.0.0.1%')`).Scan(&all))
	require.Zero(t, all)
}

func TestWidgetAPI_CanonicalOriginsAndDecimalCapsRoundTrip(t *testing.T) {
	f := newWidgetAPIFixture(t)
	path := widgetPathFor("org-a", f.agentA, "")
	body := `{"enabled":true,"allowedOrigins":["https://BÜCHER.example","https://xn--bcher-kva.example:443"],"citationVisibility":"snippet","identityForm":"off","greeting":"","locale":"en","dailyUsd":0.00015,"visitorDailyUsd":1.23445}`
	res := send(f.router, http.MethodPut, path, body, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	created := dataOf(t, res)
	require.Equal(t, []any{"https://xn--bcher-kva.example"}, created["allowedOrigins"])
	require.Equal(t, 0.0002, created["dailyUsd"])
	require.Equal(t, 1.2345, created["visitorDailyUsd"])
	var daily, visitor string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT daily_usd::text, visitor_daily_usd::text FROM widgets WHERE id = $1`, created["id"]).Scan(&daily, &visitor))
	require.Equal(t, "0.0002", daily)
	require.Equal(t, "1.2345", visitor)
	get := send(f.router, http.MethodGet, path, "", nil)
	require.Equal(t, http.StatusOK, get.Code)
	require.Equal(t, created, dataOf(t, get))
	res = send(f.router, http.MethodPut, path, body, nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, created["dailyUsd"], dataOf(t, res)["dailyUsd"])
	require.Equal(t, created["visitorDailyUsd"], dataOf(t, res)["visitorDailyUsd"])
}

func TestWidgetAPI_BadOriginIs400WithTheIndexOnly(t *testing.T) {
	f := newWidgetAPIFixture(t)
	path := widgetPathFor("org-a", f.agentA, "")
	for _, bad := range []string{"https://*.x.com", "https://x.com/path", "http://shop.example.com", "https://u:p@x.com", "x.com"} {
		res := send(f.router, http.MethodPut, path, widgetBody(`"`+widgetAPIDevOrigin+`","`+bad+`"`), nil)
		require.Equal(t, http.StatusBadRequest, res.Code, bad)
		e := errorOf(t, res)
		require.Equal(t, "WIDGET_ORIGIN_INVALID", e["code"])
		require.Equal(t, map[string]any{"origin": float64(1)}, e["details"])
		require.NotContains(t, res.Body.String(), "x.com", "the response never echoes the entry")
	}
	var widgets int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM widgets`).Scan(&widgets))
	require.Zero(t, widgets, "a refused PUT stores nothing")
}

func TestWidgetAPI_ValidationRefusals(t *testing.T) {
	f := newWidgetAPIFixture(t)
	path := widgetPathFor("org-a", f.agentA, "")
	for name, body := range map[string]string{
		"greeting too long":  strings.Replace(widgetBody(""), "Xin chào", strings.Repeat("a", 41), 1),
		"too many origins":   widgetBody(`"https://a.example","https://b.example","https://c.example","https://d.example"`),
		"negative cap":       strings.Replace(widgetBody(""), `"locale"`, `"dailyUsd":-1,"locale"`, 1),
		"bad accent":         strings.Replace(widgetBody(""), `"locale"`, `"accentColor":"red","locale"`, 1),
		"bad visibility":     strings.Replace(widgetBody(""), `"snippet"`, `"all"`, 1),
		"retention too long": strings.Replace(widgetBody(""), `"locale"`, `"retentionDays":4000,"locale"`, 1),
		"unknown field":      strings.Replace(widgetBody(""), `"enabled":true`, `"enabled":true,"tenantId":"org-b"`, 1),
	} {
		res := send(f.router, http.MethodPut, path, body, nil)
		require.GreaterOrEqual(t, res.Code, 400, name)
		require.Less(t, res.Code, 500, name)
	}
	var widgets int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM widgets`).Scan(&widgets))
	require.Zero(t, widgets)
}

func TestWidgetAPI_OrgBSeesNothingOfOrgA(t *testing.T) {
	f := newWidgetAPIFixture(t)
	put := send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA, ""), widgetBody(`"`+widgetAPIDevOrigin+`"`), nil)
	require.Equal(t, http.StatusOK, put.Code)

	// org B asking about org A's Agent: every route answers 404 and nothing of A changes.
	cross := widgetPathFor("org-b", f.agentA, "")
	for _, tc := range []struct{ method, path, code string }{
		{http.MethodGet, cross, "WIDGET_NOT_FOUND"},
		{http.MethodPut, cross, "AGENT_NOT_FOUND"},
		{http.MethodPost, cross + "/rotate-key", "WIDGET_NOT_FOUND"},
		{http.MethodDelete, cross, "WIDGET_NOT_FOUND"},
	} {
		body := ""
		if tc.method == http.MethodPut {
			body = widgetBody("")
		}
		res := send(f.router, tc.method, tc.path, body, nil)
		require.Equal(t, http.StatusNotFound, res.Code, tc.method+" "+tc.path)
		require.Equal(t, tc.code, errorOf(t, res)["code"], tc.method)
	}
	// org B's own Agent has no widget either, and org A's is untouched.
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodGet, widgetPathFor("org-b", f.agentB, ""), "", nil).Code)
	after := send(f.router, http.MethodGet, widgetPathFor("org-a", f.agentA, ""), "", nil)
	require.Equal(t, http.StatusOK, after.Code)
	require.Equal(t, dataOf(t, put)["publicKey"], dataOf(t, after)["publicKey"])
	require.Equal(t, []string{"widget.created"}, f.audits(t, "org-a"))
	require.Empty(t, f.audits(t, "org-b"))
}

func TestWidgetAPI_AgentOfAnotherOrgIsAgentNotFound(t *testing.T) {
	f := newWidgetAPIFixture(t)
	res := send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentB, ""), widgetBody(""), nil)
	require.Equal(t, http.StatusNotFound, res.Code)
	require.Equal(t, "AGENT_NOT_FOUND", errorOf(t, res)["code"])
	res = send(f.router, http.MethodPut, widgetPathFor("org-a", uuid.New(), ""), widgetBody(""), nil)
	require.Equal(t, "AGENT_NOT_FOUND", errorOf(t, res)["code"])
	var widgets int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM widgets`).Scan(&widgets))
	require.Zero(t, widgets)
}

func TestWidgetAPI_OneWidgetPerAgentAndKeysAreUnique(t *testing.T) {
	f := newWidgetAPIFixture(t)
	a := dataOf(t, send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA, ""), widgetBody(""), nil))
	b := dataOf(t, send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA2, ""), widgetBody(""), nil))
	require.NotEqual(t, a["publicKey"], b["publicKey"])
	require.NotEqual(t, a["id"], b["id"])
}

func TestWidgetAPI_TodaySpendSumsOnlyThisWidgetsLedgerRowsSinceMidnightUTC(t *testing.T) {
	f := newWidgetAPIFixture(t)
	path := widgetPathFor("org-a", f.agentA, "")
	created := dataOf(t, send(f.router, http.MethodPut, path, widgetBody(""), nil))
	other := dataOf(t, send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA2, ""), widgetBody(""), nil))
	insert := func(widgetID any, cost float64, createdAt time.Time) {
		_, err := f.pool.Exec(context.Background(), `INSERT INTO llm_usage (call_key, tenant_id, provider, model_ref, role, cost_usd, cost_source, outcome, widget_id, created_at)
			VALUES ($1, 'org-a', 'p', 'm', 'chat.default', $2, 'provider', 'success', $3, $4)`, uuid.NewString(), cost, widgetID, createdAt)
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	insert(created["id"], 0.25, startOfDay.Add(time.Second))
	insert(created["id"], 0.5, startOfDay.Add(time.Second))
	insert(created["id"], 9, startOfDay.Add(-time.Second))
	insert(other["id"], 4, startOfDay.Add(time.Second))
	insert(nil, 7, startOfDay.Add(time.Second))

	res := send(f.router, http.MethodGet, path, "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.InDelta(t, 0.75, dataOf(t, res)["todaySpendUsd"], 1e-9)
}

func TestWidgetAPI_DeleteTakesVisitorsAndConversationsAndKeepsCostRows(t *testing.T) {
	f := newWidgetAPIFixture(t)
	ctx := context.Background()
	path := widgetPathFor("org-a", f.agentA, "")
	created := dataOf(t, send(f.router, http.MethodPut, path, widgetBody(""), nil))
	id := created["id"].(string)
	const visitor = "vis_0123456789abcdefghijkl"
	_, err := f.pool.Exec(ctx, `INSERT INTO widget_visitors (id, tenant_id, widget_id, credential_hash) VALUES ($1, 'org-a', $2, '\x00')`, visitor, id)
	require.NoError(t, err)
	for range 2 {
		_, err = f.pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id, channel, widget_id, visitor_id) VALUES ($1, 'org-a', $2, NULL, 'widget', $3, $4)`,
			uuid.New(), f.agentA, id, visitor)
		require.NoError(t, err)
	}
	user := seedUser(t, f.pool, "owner@test.local")
	_, err = f.pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES ($1, 'org-a', $2, $3)`, uuid.New(), f.agentA, user)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO llm_usage (call_key, tenant_id, provider, model_ref, role, cost_usd, cost_source, outcome, widget_id, visitor_id)
		VALUES ('k1', 'org-a', 'p', 'm', 'chat.default', 1, 'provider', 'success', $1, $2)`, id, visitor)
	require.NoError(t, err)

	res := send(f.router, http.MethodDelete, path, "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.EqualValues(t, 2, dataOf(t, res)["removedConversations"])

	count := func(query string) int {
		var n int
		require.NoError(t, f.pool.QueryRow(ctx, query).Scan(&n))
		return n
	}
	require.Zero(t, count(`SELECT count(*) FROM widgets`))
	require.Zero(t, count(`SELECT count(*) FROM widget_visitors`))
	require.Equal(t, 1, count(`SELECT count(*) FROM conversations`), "the app conversation of the same Agent stays")
	require.Equal(t, 1, count(`SELECT count(*) FROM llm_usage`), "cost rows are never deleted")
	var metadata string
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT metadata::text FROM audit_events WHERE action = 'widget.deleted'`).Scan(&metadata))
	require.JSONEq(t, `{"agentId":"`+f.agentA.String()+`","removedConversations":2}`, metadata)
}

func TestWidgetAPI_TheAgentDeleteCascadesToItsWidget(t *testing.T) {
	f := newWidgetAPIFixture(t)
	send(f.router, http.MethodPut, widgetPathFor("org-a", f.agentA, ""), widgetBody(""), nil)
	_, err := f.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, f.agentA)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, send(f.router, http.MethodGet, widgetPathFor("org-a", f.agentA, ""), "", nil).Code)
}
