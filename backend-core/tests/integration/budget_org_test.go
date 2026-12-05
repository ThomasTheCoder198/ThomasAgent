package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	budgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/controller"
	budgetdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/dto"
	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	orgmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const (
	budgetOrgA             = testOrgID // the chat fixture's org
	budgetOrgB             = "org-b"
	budgetOrgPath          = "/api/v1/orgs/%s/budget"
	budgetOrgRaisePath     = "/api/v1/orgs/%s/budget/raise-today"
	budgetOrgPlatformDaily = 100.0 // far above every spend here, so only the org caps can refuse
	budgetOrgCapUSD        = 1.0
	budgetOrgSpentA        = 1.5
	budgetOrgSpentB        = 5.0 // more than org A's cap: org B's spend must never trip org A, nor org A's trip org B
	budgetOrgRaisedUSD     = 3.0
	budgetOrgTurnCostUSD   = 0.01
	budgetOrgMigration     = "20261031000001_budget_limits_org_caps.sql"
	budgetOrgPriorVersion  = "20261029000001_eval_candidates.sql"
)

// mountOrgBudgetRoutes registers the three org routes exactly as cmd/core/routes.go registerOrgRoutes does.
func mountOrgBudgetRoutes(routes gin.IRoutes, controller *budgetcontroller.BudgetController) {
	routes.GET(fmt.Sprintf(budgetOrgPath, ":orgId"), controller.HandleGetOrgBudget)
	routes.PUT(fmt.Sprintf(budgetOrgPath, ":orgId"), controller.HandleUpdateOrgLimits)
	routes.POST(fmt.Sprintf(budgetOrgRaisePath, ":orgId"), controller.HandleRaiseOrgToday)
}

func decodeOrgBudget(t *testing.T, response *httptest.ResponseRecorder) budgetdto.OrgStatusResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct{ Data budgetdto.OrgStatusResponse }
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	return body.Data
}

func budgetOrgErrorCode(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct{ Error struct{ Code string } }
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	return body.Error.Code
}

// insertSpend writes one priced ledger row for the tenant, stamped now so it falls in today's UTC window.
func insertSpend(t *testing.T, pool *pgxpool.Pool, key, tenantID string, usd float64) {
	t.Helper()
	_, err := usagerepository.NewUsageRepo().InsertEntry(t.Context(), pool, ledgerEntry(key, tenantID, time.Now().UTC(), costPtr(usd)))
	require.NoError(t, err)
}

// withOrgBudgetGuard is withRealBudget with a platform cap no test spend reaches; the guard it builds is handed back
// so the fixture can mount the same service's org routes.
func withOrgBudgetGuard(guard *budgetservice.BudgetService) func(*workerFixture, *chatservice.RunDeps) {
	return func(f *workerFixture, deps *chatservice.RunDeps) {
		withRealBudget(f, deps)
		*guard = budgetservice.NewBudgetService(f.pool, budgetrepository.NewBudgetRepo(), usagerepository.NewUsageRepo(),
			config.BudgetConfig{DailyUSD: budgetOrgPlatformDaily, RunUSD: budgetChatRunUSD, MaxUSD: budgetMaxUSD}, time.Now)
		deps.Budget = *guard
	}
}

func budgetOrgChatBody(conversation, agent uuid.UUID, text string) string {
	return fmt.Sprintf(`{"id":%q,"agentId":%q,"trigger":"submit-message","message":{"id":%q,"role":"user","parts":[{"type":"text","text":%q}]}}`,
		conversation, agent, "u-"+uuid.NewString(), text)
}

// TestBudgetOrg_ACappedOrgIsRefusedWhileAnotherOrgStillChats is the tenancy test of Review Focus 5 over the real chat
// route, the real run loop and the real ledger: org A's cap trips org A only, org B's own (larger) spend trips nobody,
// each org's status shows its own spend, and raising org A's cap leaves org B alone.
func TestBudgetOrg_ACappedOrgIsRefusedWhileAnotherOrgStillChats(t *testing.T) {
	var guard budgetservice.BudgetService
	f := newChatHTTPFixture(t, chatHTTPOptions{runDeps: withOrgBudgetGuard(&guard)})
	mountOrgBudgetRoutes(f.router, budgetcontroller.NewBudgetController(guard, testMaxBodyBytes))
	seedReadyOrg(t, f.pool, budgetOrgB)
	agentB := seedAgent(t, f.pool, budgetOrgB, "B")
	insertSpend(t, f.pool, "org-a-spent", budgetOrgA, budgetOrgSpentA)
	insertSpend(t, f.pool, "org-b-spent", budgetOrgB, budgetOrgSpentB)
	cost := budgetOrgTurnCostUSD
	f.llm.Push(
		genkitxtest.Turn{Text: "Chào bạn B.", InputTokens: 10, OutputTokens: 3, Cost: &cost},
		genkitxtest.Turn{Text: "Chào bạn A.", InputTokens: 10, OutputTokens: 3, Cost: &cost},
	)
	call := func(org, method, path, body string) *httptest.ResponseRecorder {
		return send(f.router, method, path, body, map[string]string{headerTestOrg: org})
	}

	// Before any org cap exists nothing is refused, whatever each org has spent.
	status := decodeOrgBudget(t, call(budgetOrgA, http.MethodGet, fmt.Sprintf(budgetOrgPath, budgetOrgA), ""))
	require.Nil(t, status.DailyUSD)
	require.Nil(t, status.EffectiveDailyUSD)
	require.InDelta(t, budgetOrgSpentA, status.SpentTodayUSD, 1e-9)

	capped := decodeOrgBudget(t, call(budgetOrgA, http.MethodPut, fmt.Sprintf(budgetOrgPath, budgetOrgA), `{"dailyUsd":1,"runUsd":null}`))
	require.InDelta(t, budgetOrgCapUSD, *capped.DailyUSD, 1e-9)
	require.Nil(t, capped.RunUSD, "null clears (here: never set) the run cap")
	require.InDelta(t, budgetOrgCapUSD, *capped.EffectiveDailyUSD, 1e-9)
	runsBefore := countRows(t, f.pool, `SELECT count(*) FROM runs WHERE tenant_id = $1`, budgetOrgA)
	conversation := uuid.New()

	refused := f.post(context.Background(), t, fmt.Sprintf(chatPathFormat, budgetOrgA), f.submitBody(conversation, "câu của A"), headerTestOrg, budgetOrgA)
	defer refused.Body.Close()
	require.Equal(t, http.StatusPaymentRequired, refused.StatusCode)
	var refusal struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.NewDecoder(refused.Body).Decode(&refusal))
	require.Equal(t, string(errors.CodeBudgetDailyExceeded), refusal.Error.Code)
	require.Equal(t, budgetmodel.ScopeOrg, refusal.Error.Details["scope"])
	require.InDelta(t, budgetOrgSpentA, refusal.Error.Details["spentUsd"], 1e-9, "org A's own spend, not the platform total")
	require.InDelta(t, budgetOrgCapUSD, refusal.Error.Details["limitUsd"], 1e-9)
	require.NotEmpty(t, refusal.Error.Details["resetsAt"])
	require.Equal(t, runsBefore, countRows(t, f.pool, `SELECT count(*) FROM runs WHERE tenant_id = $1`, budgetOrgA), "no run for the refused send")
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1`, conversation))

	// Org B spent more than org A's cap and has no cap: it chats, and its status shows its own numbers only.
	statusB := decodeOrgBudget(t, call(budgetOrgB, http.MethodGet, fmt.Sprintf(budgetOrgPath, budgetOrgB), ""))
	require.Nil(t, statusB.DailyUSD)
	require.InDelta(t, budgetOrgSpentB, statusB.SpentTodayUSD, 1e-9, "org A's 1.5 is not in org B's status")
	answered := f.post(context.Background(), t, fmt.Sprintf(chatPathFormat, budgetOrgB), budgetOrgChatBody(uuid.New(), agentB, "câu của B"), headerTestOrg, budgetOrgB)
	defer answered.Body.Close()
	require.Equal(t, http.StatusOK, answered.StatusCode)
	done, _ := sseUntil(t, bufio.NewReader(answered.Body), doneFrame)
	require.Equal(t, doneFrame, done)

	// Raising org A's cap lets org A chat again and does not touch org B.
	raised := decodeOrgBudget(t, call(budgetOrgA, http.MethodPost, fmt.Sprintf(budgetOrgRaisePath, budgetOrgA), `{"dailyUsd":3}`))
	require.InDelta(t, budgetOrgRaisedUSD, *raised.EffectiveDailyUSD, 1e-9)
	require.InDelta(t, budgetOrgCapUSD, *raised.DailyUSD, 1e-9, "the saved cap is unchanged; only today's override is raised")
	resumed := f.post(context.Background(), t, fmt.Sprintf(chatPathFormat, budgetOrgA), f.submitBody(uuid.New(), "câu thứ hai của A"), headerTestOrg, budgetOrgA)
	defer resumed.Body.Close()
	require.Equal(t, http.StatusOK, resumed.StatusCode)
	done, _ = sseUntil(t, bufio.NewReader(resumed.Body), doneFrame)
	require.Equal(t, doneFrame, done)
	untouched := decodeOrgBudget(t, call(budgetOrgB, http.MethodGet, fmt.Sprintf(budgetOrgPath, budgetOrgB), ""))
	require.Nil(t, untouched.TodayOverrideUSD)
	require.Nil(t, untouched.DailyUSD)
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM budget_limits WHERE tenant_id = $1`, budgetOrgB), "org B never got a row")
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM budget_overrides WHERE tenant_id = $1`, budgetOrgB))
}

// budgetOrgHTTPFixture mounts the org routes behind the real session and RequireOrg middleware, as cmd/core does, with
// two orgs, the platform owner's session and a session that belongs to org B's tenant.
type budgetOrgHTTPFixture struct {
	router     http.Handler
	auth       *authFixture
	orgA, orgB orgmodel.Organization
	platform   map[string]string // cookie and CSRF headers of the platform owner
	orgBUser   map[string]string // the same for a session whose tenant is org B
	ownerID    uuid.UUID
}

func sessionHeaders(token, csrf string) map[string]string {
	return map[string]string{"Cookie": authutil.SessionCookie + "=" + token, authutil.CSRFHeader: csrf}
}

func newBudgetOrgHTTPFixture(t *testing.T) *budgetOrgHTTPFixture {
	t.Helper()
	auth, _ := newAuthFixture(t)
	fake := newFakeRagx(t)
	organizations, _, _ := proxyServices(t, fake, auth.pool, &bytes.Buffer{})
	externalParsing := true
	orgA, err := organizations.CreateOrganization(platformContext(t.Context()), orgmodel.OrganizationInput{Name: "Org A", ExternalParsing: &externalParsing})
	require.NoError(t, err)
	orgB, err := organizations.CreateOrganization(platformContext(t.Context()), orgmodel.OrganizationInput{Name: "Org B", ExternalParsing: &externalParsing})
	require.NoError(t, err)
	// The platform's own budget row, which no org operation may touch.
	_, err = auth.pool.Exec(t.Context(), `INSERT INTO budget_limits (tenant_id, daily_usd, run_usd) VALUES ($1, $2, $3)`,
		tenant.PlatformID, budgetOrgPlatformDaily, budgetChatRunUSD)
	require.NoError(t, err)
	usage := usagerepository.NewUsageRepo()
	insertSpend(t, auth.pool, "orgs-a", orgA.ID, budgetOrgSpentA)
	insertSpend(t, auth.pool, "orgs-b", orgB.ID, budgetOrgSpentB)
	insertSpend(t, auth.pool, "orgs-platform", tenant.PlatformID, 0.25)
	service := budgetservice.NewBudgetService(auth.pool, budgetrepository.NewBudgetRepo(), usage,
		config.BudgetConfig{DailyUSD: budgetOrgPlatformDaily, RunUSD: budgetChatRunUSD, MaxUSD: budgetMaxUSD}, time.Now)
	router := httpx.NewRouter(nil)
	session := router.Group("", authmiddleware.RequireSession(auth, false))
	mountOrgBudgetRoutes(session.Group("", orgmiddleware.RequireOrg(organizations)), budgetcontroller.NewBudgetController(service, budgetBodyMaxSize))

	user, issued, err := auth.Login(platformContext(t.Context()), ownerEmail, ownerPassword)
	require.NoError(t, err)
	// A user whose tenant is org B: EnsureOwner creates the configured owner in the tenant of ctx.
	orgBCtx := tenant.WithID(t.Context(), orgB.ID)
	require.NoError(t, auth.EnsureOwner(orgBCtx))
	_, orgBSession, err := auth.Login(orgBCtx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	return &budgetOrgHTTPFixture{router: router, auth: auth, orgA: orgA, orgB: orgB, ownerID: user.ID,
		platform: sessionHeaders(issued.Token, issued.CSRFToken), orgBUser: sessionHeaders(orgBSession.Token, orgBSession.CSRFToken)}
}

func (f *budgetOrgHTTPFixture) call(headers map[string]string, method, path, body string) *httptest.ResponseRecorder {
	return send(f.router, method, path, body, headers)
}

func (f *budgetOrgHTTPFixture) path(format, org string) string { return fmt.Sprintf(format, org) }

func TestBudgetOrg_RoutesSitBehindRequireOrgAndNeverCrossOrgs(t *testing.T) {
	f := newBudgetOrgHTTPFixture(t)

	// An unauthenticated caller gets nothing, and a write without the CSRF header is refused like every other write.
	require.Equal(t, http.StatusUnauthorized, f.call(nil, http.MethodGet, f.path(budgetOrgPath, f.orgA.ID), "").Code)
	noCSRF := map[string]string{"Cookie": f.platform["Cookie"]}
	require.Equal(t, http.StatusForbidden, f.call(noCSRF, http.MethodPut, f.path(budgetOrgPath, f.orgA.ID), `{"dailyUsd":1,"runUsd":1}`).Code)

	// The operator manages org A; org B is a different row set.
	seen := decodeOrgBudget(t, f.call(f.platform, http.MethodGet, f.path(budgetOrgPath, f.orgA.ID), ""))
	require.Nil(t, seen.DailyUSD)
	require.InDelta(t, budgetOrgSpentA, seen.SpentTodayUSD, 1e-9, "org A's spend: not org B's 5.0, not the platform's 0.25")
	saved := decodeOrgBudget(t, f.call(f.platform, http.MethodPut, f.path(budgetOrgPath, f.orgA.ID), `{"dailyUsd":2,"runUsd":0.4}`))
	require.InDelta(t, 2, *saved.DailyUSD, 1e-9)
	require.InDelta(t, 0.4, *saved.RunUSD, 1e-9)
	other := decodeOrgBudget(t, f.call(f.platform, http.MethodGet, f.path(budgetOrgPath, f.orgB.ID), ""))
	require.Nil(t, other.DailyUSD, "org A's cap is not org B's")
	require.InDelta(t, budgetOrgSpentB, other.SpentTodayUSD, 1e-9)

	// A session of org B's tenant cannot see or change org A's budget: RequireOrg answers 404 for every method.
	for method, body := range map[string]string{http.MethodGet: "", http.MethodPut: `{"dailyUsd":50,"runUsd":50}`} {
		res := f.call(f.orgBUser, method, f.path(budgetOrgPath, f.orgA.ID), body)
		require.Equal(t, http.StatusNotFound, res.Code, method)
		require.Equal(t, string(errors.CodeNotFound), budgetOrgErrorCode(t, res), method)
	}
	require.Equal(t, http.StatusNotFound, f.call(f.orgBUser, http.MethodPost, f.path(budgetOrgRaisePath, f.orgA.ID), `{"dailyUsd":9}`).Code)
	require.Equal(t, http.StatusNotFound, f.call(f.platform, http.MethodGet, f.path(budgetOrgPath, uuid.NewString()), "").Code, "an unknown org")
	require.Equal(t, http.StatusNotFound, f.call(f.platform, http.MethodGet, f.path(budgetOrgPath, tenant.PlatformID), "").Code,
		"the platform tenant is never an org: its budget row is not reachable through the org routes")
	unchanged := decodeOrgBudget(t, f.call(f.platform, http.MethodGet, f.path(budgetOrgPath, f.orgA.ID), ""))
	require.InDelta(t, 2, *unchanged.DailyUSD, 1e-9, "the refused writes changed nothing")

	// Stored state: the platform row is untouched and only org A has a row.
	rows, err := f.auth.pool.Query(t.Context(), `SELECT tenant_id, daily_usd::float8, run_usd::float8 FROM budget_limits ORDER BY tenant_id`)
	require.NoError(t, err)
	defer rows.Close()
	stored := map[string][2]float64{}
	for rows.Next() {
		var id string
		var daily, run float64
		require.NoError(t, rows.Scan(&id, &daily, &run))
		stored[id] = [2]float64{daily, run}
	}
	require.NoError(t, rows.Err())
	require.Equal(t, map[string][2]float64{
		tenant.PlatformID: {budgetOrgPlatformDaily, budgetChatRunUSD},
		f.orgA.ID:         {2, 0.4},
	}, stored)
	require.Zero(t, countRows(t, f.auth.pool, `SELECT count(*) FROM budget_overrides`))
}

func TestBudgetOrg_ValidationRaiseAndClear(t *testing.T) {
	f := newBudgetOrgHTTPFixture(t)
	put := func(body string) *httptest.ResponseRecorder {
		return f.call(f.platform, http.MethodPut, f.path(budgetOrgPath, f.orgA.ID), body)
	}
	require.Equal(t, []map[string]string{{"field": "runUsd", "code": "REQUIRED"}}, validationFields(t, put(`{"dailyUsd":2}`)),
		"a body that names one cap cannot clear the other by omission")
	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "REQUIRED"}}, validationFields(t, put(`{"runUsd":1}`)))
	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}}, validationFields(t, put(`{"dailyUsd":0,"runUsd":null}`)), "0 is not 'no cap'")
	require.Equal(t, []map[string]string{{"field": "runUsd", "code": "INVALID"}}, validationFields(t, put(`{"dailyUsd":null,"runUsd":-1}`)))
	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}},
		validationFields(t, put(fmt.Sprintf(`{"dailyUsd":%v,"runUsd":null}`, budgetMaxUSD+1))))
	require.Zero(t, countRows(t, f.auth.pool, `SELECT count(*) FROM budget_limits WHERE tenant_id = $1`, f.orgA.ID), "rejected requests write nothing")

	raise := func(body string) *httptest.ResponseRecorder {
		return f.call(f.platform, http.MethodPost, f.path(budgetOrgRaisePath, f.orgA.ID), body)
	}
	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}}, validationFields(t, raise(`{"dailyUsd":5}`)), "no daily cap, nothing to raise")

	runOnly := decodeOrgBudget(t, put(`{"dailyUsd":null,"runUsd":0.3}`))
	require.Nil(t, runOnly.DailyUSD)
	require.InDelta(t, 0.3, *runOnly.RunUSD, 1e-9, "a run cap alone is a valid org budget")
	dailyOnly := decodeOrgBudget(t, put(`{"dailyUsd":2,"runUsd":null}`))
	require.InDelta(t, 2, *dailyOnly.DailyUSD, 1e-9)
	require.Nil(t, dailyOnly.RunUSD)

	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}}, validationFields(t, raise(`{"dailyUsd":2}`)), "equal to the cap is not a raise")
	raised := decodeOrgBudget(t, raise(`{"dailyUsd":4}`))
	require.InDelta(t, 4, *raised.EffectiveDailyUSD, 1e-9)
	require.InDelta(t, 4, *raised.TodayOverrideUSD, 1e-9)

	cleared := decodeOrgBudget(t, put(`{"dailyUsd":null,"runUsd":null}`))
	require.Nil(t, cleared.DailyUSD)
	require.Nil(t, cleared.RunUSD)
	require.Nil(t, cleared.EffectiveDailyUSD, "cleared means no org cap again, never a zero budget")
	require.Equal(t, 1, countRows(t, f.auth.pool, `SELECT count(*) FROM budget_limits WHERE tenant_id = $1 AND daily_usd IS NULL AND run_usd IS NULL`, f.orgA.ID),
		"a saved row without caps replaces the config seed")

	// Audit: one event per successful write, each in the org's own tenant with the old and new caps.
	auditRows, err := f.auth.pool.Query(t.Context(), `SELECT tenant_id, actor, action, target_type, target_id FROM audit_events WHERE action LIKE 'budget.%' ORDER BY created_at`)
	require.NoError(t, err)
	defer auditRows.Close()
	var actions []string
	for auditRows.Next() {
		var tenantID, actor, action, targetType, targetID string
		require.NoError(t, auditRows.Scan(&tenantID, &actor, &action, &targetType, &targetID))
		require.Equal(t, f.orgA.ID, tenantID, "the audit row belongs to the org, not the platform")
		require.Equal(t, f.orgA.ID, targetID)
		require.Equal(t, "budget", targetType)
		require.Equal(t, "user:"+f.ownerID.String(), actor)
		actions = append(actions, action)
	}
	require.NoError(t, auditRows.Err())
	require.Equal(t, []string{"budget.org_limits_updated", "budget.org_limits_updated", "budget.org_raised_today", "budget.org_limits_updated"}, actions)
}

// The spend an org's cap is checked against is that org's ledger rows only (Plan Step 1: TestSumCostForTenant…).
func TestBudgetOrg_SumCostForTenantOnlyCountsThatTenant(t *testing.T) {
	pool := pgtest.Start(t)
	repo := usagerepository.NewUsageRepo()
	dayStart := time.Date(2026, time.October, 21, 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.AddDate(0, 0, 1)
	inDay := dayStart.Add(10 * time.Hour)
	for _, entry := range []struct {
		key, tenant string
		at          time.Time
		cost        *float64
	}{
		{"t-a-1", "org-a", inDay, costPtr(0.50)},
		{"t-a-2", "org-a", inDay.Add(time.Minute), costPtr(0.25)},
		{"t-b-1", "org-b", inDay, costPtr(3.00)},
		{"t-a-unpriced", "org-a", inDay, nil},
		{"t-a-yesterday", "org-a", dayStart.Add(-time.Second), costPtr(40)},
		{"t-a-next-day", "org-a", dayEnd, costPtr(50)},
	} {
		_, err := repo.InsertEntry(t.Context(), pool, ledgerEntry(entry.key, entry.tenant, entry.at, entry.cost))
		require.NoError(t, err)
	}
	cost, unpriced, err := repo.SumCostForTenant(t.Context(), pool, "org-a", dayStart, dayEnd)
	require.NoError(t, err)
	require.InDelta(t, 0.75, cost, 1e-9, "org B's 3.00 and the rows outside [from, to) are not in it")
	require.Equal(t, int64(1), unpriced, "the NULL-cost row is counted, not guessed")

	cost, unpriced, err = repo.SumCostForTenant(t.Context(), pool, "org-nobody", dayStart, dayEnd)
	require.NoError(t, err)
	require.Zero(t, cost)
	require.Zero(t, unpriced)
}

// Migration 20261031000001 lets an org hold a daily cap without a run cap (or the reverse) and keeps the platform row
// complete. Both directions run on pgtest's throwaway container, never on a dev database.
func TestBudgetOrgMigration_DownAndUpAgain(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	url := pool.Config().ConnString()
	insert := func(tenantID string, daily, run any) error {
		_, err := pool.Exec(ctx, `INSERT INTO budget_limits (tenant_id, daily_usd, run_usd) VALUES ($1, $2, $3)`, tenantID, daily, run)
		return err
	}
	nullable := func(column string) string {
		var isNullable string
		require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_name = 'budget_limits' AND column_name = $1`, column).Scan(&isNullable))
		return isNullable
	}

	// Up: an org may leave either cap NULL; the platform row may not.
	require.NoError(t, insert(tenant.PlatformID, 5.0, 0.5))
	require.NoError(t, insert("org-full", 2.0, 0.4))
	require.NoError(t, insert("org-daily-only", 2.0, nil))
	require.NoError(t, insert("org-run-only", nil, 0.4))
	require.NoError(t, insert("org-empty", nil, nil))
	require.Equal(t, "YES", nullable("daily_usd"))
	require.Equal(t, "YES", nullable("run_usd"))
	require.Error(t, insert("org-zero", 0.0, nil), "a cap that is set must still be > 0")
	_, err := pool.Exec(ctx, `UPDATE budget_limits SET run_usd = NULL WHERE tenant_id = $1`, tenant.PlatformID)
	require.Error(t, err, "the database keeps the platform row complete")
	_, err = pool.Exec(ctx, `UPDATE budget_limits SET daily_usd = NULL WHERE tenant_id = $1`, tenant.PlatformID)
	require.Error(t, err)

	// Down: only the migration's own change is reverted. Rows that cannot satisfy NOT NULL are org rows and go.
	require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, budgetOrgPriorVersion))
	require.Equal(t, "NO", nullable("daily_usd"))
	require.Equal(t, "NO", nullable("run_usd"))
	remaining := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT tenant_id FROM budget_limits`)
	require.NoError(t, err)
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		remaining[id] = true
	}
	rows.Close()
	require.Equal(t, map[string]bool{tenant.PlatformID: true, "org-full": true}, remaining, "the platform row and complete org rows survive Down")
	require.Error(t, insert("org-after-down", 2.0, nil), "NOT NULL is back")

	// Up again restores the nullable shape.
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	require.Equal(t, "YES", nullable("daily_usd"))
	require.NoError(t, insert("org-daily-only-again", 2.0, nil))
	_, err = pool.Exec(ctx, `UPDATE budget_limits SET run_usd = NULL WHERE tenant_id = $1`, tenant.PlatformID)
	require.Error(t, err)
}

// This is the extra cost of the org half of CheckDaily on the real database (R-8v: no e2e latency is measured). It
// times the platform-only check (the platform tenant skips the org half), an org without an org cap (one limits
// lookup) and an org with a cap (limits, override and spend sum). The figures go to the report; the only assertion
// is that the three variants ran and the capped one stayed below a generous bound, so the test cannot flake.
func TestBudgetOrg_CheckDailyExtraQueryCost(t *testing.T) {
	pool := pgtest.Start(t)
	usage := usagerepository.NewUsageRepo()
	service := budgetservice.NewBudgetService(pool, budgetrepository.NewBudgetRepo(), usage,
		config.BudgetConfig{DailyUSD: budgetOrgPlatformDaily, RunUSD: budgetChatRunUSD, MaxUSD: budgetMaxUSD}, time.Now)
	const orgWithCap, orgWithoutCap, spendRows, iterations = "org-capped", "org-uncapped", 2000, 300
	for i := 0; i < spendRows; i++ { // a ledger of the size the platform check already sums over
		tenantID := orgWithCap
		if i%2 == 0 {
			tenantID = orgWithoutCap
		}
		insertSpend(t, pool, fmt.Sprintf("bench-%d", i), tenantID, 0.0001)
	}
	_, err := pool.Exec(t.Context(), `INSERT INTO budget_limits (tenant_id, daily_usd) VALUES ($1, $2)`, orgWithCap, budgetOrgPlatformDaily)
	require.NoError(t, err)

	measure := func(ctx context.Context) time.Duration {
		for i := 0; i < iterations/10; i++ { // warm the pool and the plan cache
			require.NoError(t, service.CheckDaily(ctx))
		}
		start := time.Now()
		for i := 0; i < iterations; i++ {
			require.NoError(t, service.CheckDaily(ctx))
		}
		return time.Since(start) / iterations
	}
	platformOnly := measure(tenant.WithID(t.Context(), tenant.PlatformID))
	noOrgCap := measure(tenant.WithID(t.Context(), orgWithoutCap))
	withOrgCap := measure(tenant.WithID(t.Context(), orgWithCap))
	t.Logf("CheckDaily per call over %d ledger rows, %d iterations each: platform tenant (no org half) %v; org without cap %v (+%v); org with cap %v (+%v)",
		spendRows, iterations, platformOnly, noOrgCap, noOrgCap-platformOnly, withOrgCap, withOrgCap-platformOnly)
	require.Less(t, withOrgCap, 250*time.Millisecond)
}
