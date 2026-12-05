package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	budgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/controller"
	budgetdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/dto"
	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
)

const (
	budgetPath        = "/api/v1/budget"
	budgetRaisePath   = "/api/v1/budget/raise-today"
	budgetSeedDaily   = 5.0
	budgetSeedRun     = 0.5
	budgetMaxUSD      = 1000.0
	budgetBodyMaxSize = 4 << 10
)

// budgetNow is fixed so the UTC day, and with it the spend window, does not depend on when the suite runs.
var budgetNow = time.Date(2026, time.October, 21, 12, 0, 0, 0, time.UTC)

type budgetFixture struct {
	router  http.Handler
	auth    *authFixture
	headers map[string]string
	csrf    string
	userID  uuid.UUID
}

// newBudgetFixture mounts the budget routes behind the real session middleware, as cmd/core/routes.go does, and logs
// the owner in. Spend: two platform-and-org calls today (1.25 + 0.5), one unpriced call, and 100 yesterday.
func newBudgetFixture(t *testing.T) *budgetFixture {
	t.Helper()
	auth, _ := newAuthFixture(t)
	usage := usagerepository.NewUsageRepo()
	for _, entry := range []usagemodel.Entry{
		ledgerEntry("b-yesterday", tenant.PlatformID, budgetNow.Add(-13*time.Hour), costPtr(100)),
		ledgerEntry("b-platform", tenant.PlatformID, budgetNow.Add(-9*time.Hour), costPtr(1.25)),
		ledgerEntry("b-org", "org-a", budgetNow.Add(-time.Hour), costPtr(0.5)),
		ledgerEntry("b-unknown", "org-b", budgetNow.Add(-time.Minute), nil),
	} {
		_, err := usage.InsertEntry(t.Context(), auth.pool, entry)
		require.NoError(t, err)
	}
	cfg := config.BudgetConfig{DailyUSD: budgetSeedDaily, RunUSD: budgetSeedRun, MaxUSD: budgetMaxUSD}
	service := budgetservice.NewBudgetService(auth.pool, budgetrepository.NewBudgetRepo(), usage, cfg, func() time.Time { return budgetNow })
	controller := budgetcontroller.NewBudgetController(service, budgetBodyMaxSize)
	router := httpx.NewRouter(nil)
	session := router.Group("", authmiddleware.RequireSession(auth, false))
	session.GET(budgetPath, controller.HandleGetBudget)
	session.PUT(budgetPath, controller.HandleUpdateLimits)
	session.POST(budgetRaisePath, controller.HandleRaiseToday)

	user, issued, err := auth.Login(tenant.WithID(t.Context(), tenant.PlatformID), ownerEmail, ownerPassword)
	require.NoError(t, err)
	return &budgetFixture{router: router, auth: auth, userID: user.ID, csrf: issued.CSRFToken, headers: map[string]string{
		"Cookie":            authutil.SessionCookie + "=" + issued.Token,
		authutil.CSRFHeader: issued.CSRFToken,
	}}
}

func (f *budgetFixture) call(method, path, body string) *httptest.ResponseRecorder {
	return send(f.router, method, path, body, f.headers)
}

func decodeBudget(t *testing.T, response *httptest.ResponseRecorder) budgetdto.StatusResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct{ Data budgetdto.StatusResponse }
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	return body.Data
}

func validationFields(t *testing.T, response *httptest.ResponseRecorder) []map[string]string {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	var body struct {
		Error struct {
			Code    string
			Details struct{ Fields []map[string]string }
		}
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "VALIDATION_FAILED", body.Error.Code)
	return body.Error.Details.Fields
}

func TestBudgetAPI_GetPutRaise(t *testing.T) {
	f := newBudgetFixture(t)
	resetsAt := time.Date(2026, time.October, 22, 0, 0, 0, 0, time.UTC)

	seed := decodeBudget(t, f.call(http.MethodGet, budgetPath, ""))
	require.Equal(t, budgetdto.StatusResponse{DailyUSD: budgetSeedDaily, RunUSD: budgetSeedRun, EffectiveDailyUSD: budgetSeedDaily,
		SpentTodayUSD: 1.75, UnpricedCallsToday: 1, ResetsAt: resetsAt}, seed, "seed values, today's spend across tenants, yesterday excluded")

	delete(f.headers, authutil.CSRFHeader)
	require.Equal(t, http.StatusForbidden, f.call(http.MethodPut, budgetPath, `{"dailyUsd":6,"runUsd":0.4}`).Code, "a write needs the CSRF header")
	require.Equal(t, http.StatusForbidden, f.call(http.MethodPost, budgetRaisePath, `{"dailyUsd":9}`).Code)
	f.headers[authutil.CSRFHeader] = f.csrf

	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}}, validationFields(t, f.call(http.MethodPut, budgetPath, `{"dailyUsd":0,"runUsd":1}`)))
	require.Equal(t, []map[string]string{{"field": "runUsd", "code": "REQUIRED"}}, validationFields(t, f.call(http.MethodPut, budgetPath, `{"dailyUsd":6}`)))
	require.Equal(t, []map[string]string{{"field": "runUsd", "code": "INVALID"}}, validationFields(t, f.call(http.MethodPut, budgetPath, `{"dailyUsd":6,"runUsd":1001}`)))

	updated := decodeBudget(t, f.call(http.MethodPut, budgetPath, `{"dailyUsd":6,"runUsd":0.4}`))
	require.Equal(t, budgetdto.StatusResponse{DailyUSD: 6, RunUSD: 0.4, EffectiveDailyUSD: 6, SpentTodayUSD: 1.75, UnpricedCallsToday: 1, ResetsAt: resetsAt}, updated)

	require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}}, validationFields(t, f.call(http.MethodPost, budgetRaisePath, `{"dailyUsd":6}`)),
		"a raise must exceed the cap in force")
	override := 9.0
	raised := decodeBudget(t, f.call(http.MethodPost, budgetRaisePath, `{"dailyUsd":9}`))
	require.Equal(t, budgetdto.StatusResponse{DailyUSD: 6, RunUSD: 0.4, TodayOverrideUSD: &override, EffectiveDailyUSD: 9, SpentTodayUSD: 1.75,
		UnpricedCallsToday: 1, ResetsAt: resetsAt}, raised)

	require.Equal(t, raised, decodeBudget(t, f.call(http.MethodGet, budgetPath, "")), "GET shows what the writes stored")

	f.requireStoredRows(t, override)
}

// requireStoredRows reads the tables behind the API: the platform's rows, the actor, and one audit event per write with
// the old and new values.
func (f *budgetFixture) requireStoredRows(t *testing.T, override float64) {
	t.Helper()
	ctx := t.Context()
	var tenantID string
	var daily, run float64
	var updatedBy uuid.UUID
	require.NoError(t, f.auth.pool.QueryRow(ctx, `SELECT tenant_id, daily_usd::float8, run_usd::float8, updated_by FROM budget_limits`).Scan(&tenantID, &daily, &run, &updatedBy))
	require.Equal(t, tenant.PlatformID, tenantID)
	require.Equal(t, 6.0, daily)
	require.Equal(t, 0.4, run)
	require.Equal(t, f.userID, updatedBy)

	var day string
	var stored float64
	var createdBy uuid.UUID
	require.NoError(t, f.auth.pool.QueryRow(ctx, `SELECT tenant_id, day::text, daily_usd::float8, created_by FROM budget_overrides`).Scan(&tenantID, &day, &stored, &createdBy))
	require.Equal(t, tenant.PlatformID, tenantID)
	require.Equal(t, "2026-10-21", day)
	require.Equal(t, override, stored)
	require.Equal(t, f.userID, createdBy)

	rows, err := f.auth.pool.Query(ctx, `SELECT tenant_id, actor, action, target_type, metadata FROM audit_events WHERE action LIKE 'budget.%' ORDER BY created_at`)
	require.NoError(t, err)
	defer rows.Close()
	type event struct {
		tenant, actor, action, targetType string
		metadata                          map[string]any
	}
	var events []event
	for rows.Next() {
		var e event
		require.NoError(t, rows.Scan(&e.tenant, &e.actor, &e.action, &e.targetType, &e.metadata))
		events = append(events, e)
	}
	require.NoError(t, rows.Err())
	require.Len(t, events, 2, "one audit event per successful write, none for the rejected ones")
	require.Equal(t, event{tenant.PlatformID, "user:" + f.userID.String(), "budget.limits_updated", "budget", map[string]any{
		"old": map[string]any{"dailyUsd": budgetSeedDaily, "runUsd": budgetSeedRun},
		"new": map[string]any{"dailyUsd": 6.0, "runUsd": 0.4},
	}}, events[0])
	require.Equal(t, event{tenant.PlatformID, "user:" + f.userID.String(), "budget.raised_today", "budget", map[string]any{
		"day": "2026-10-21",
		"old": map[string]any{"effectiveDailyUsd": 6.0, "todayOverrideUsd": nil},
		"new": map[string]any{"todayOverrideUsd": override},
	}}, events[1])
}

func TestBudgetAPI_RequiresSession(t *testing.T) {
	f := newBudgetFixture(t)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, budgetPath, ""},
		{http.MethodPut, budgetPath, `{"dailyUsd":6,"runUsd":0.4}`},
		{http.MethodPost, budgetRaisePath, `{"dailyUsd":9}`},
	} {
		response := send(f.router, tc.method, tc.path, tc.body, nil)
		require.Equal(t, http.StatusUnauthorized, response.Code, tc.method+" "+tc.path)
		require.Equal(t, "UNAUTHENTICATED", errCode(t, response))
	}
}

func TestBudgetAPI_ConcurrentRaisesSerializeValidationAndAudit(t *testing.T) {
	f := newBudgetFixture(t)
	f.installBudgetOverrideDelay(t)

	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	var group sync.WaitGroup
	for _, dailyUSD := range []string{"7", "8"} {
		group.Add(1)
		go func(dailyUSD string) {
			defer group.Done()
			<-start
			responses <- f.call(http.MethodPost, budgetRaisePath, `{"dailyUsd":`+dailyUSD+`}`)
		}(dailyUSD)
	}
	close(start)
	group.Wait()
	close(responses)

	successes := 0
	validationFailures := 0
	for response := range responses {
		switch response.Code {
		case http.StatusOK:
			successes++
		case http.StatusBadRequest:
			require.Equal(t, []map[string]string{{"field": "dailyUsd", "code": "INVALID"}}, validationFields(t, response))
			validationFailures++
		default:
			t.Fatalf("unexpected concurrent raise response: %d %s", response.Code, response.Body.String())
		}
	}
	require.GreaterOrEqual(t, successes, 1)
	require.LessOrEqual(t, successes, 2)
	require.Equal(t, 2-successes, validationFailures)

	status := decodeBudget(t, f.call(http.MethodGet, budgetPath, ""))
	require.Equal(t, 8.0, status.EffectiveDailyUSD, "the highest successful raise remains effective")
	transitions := f.budgetRaiseTransitions(t)
	require.Len(t, transitions, successes)
	previous := 5.0
	for _, transition := range transitions {
		require.Equal(t, previous, transition.old, "each audit old value must be the previously committed cap")
		require.Greater(t, transition.next, transition.old)
		previous = transition.next
	}
	require.Equal(t, 8.0, previous)
}

func TestBudgetAPI_LimitUpdateRacingRaiseSerializesOldState(t *testing.T) {
	f := newBudgetFixture(t)
	f.installBudgetOverrideDelay(t)

	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	var group sync.WaitGroup
	group.Add(2)
	go func() {
		defer group.Done()
		<-start
		responses <- f.call(http.MethodPut, budgetPath, `{"dailyUsd":6,"runUsd":0.4}`)
	}()
	go func() {
		defer group.Done()
		<-start
		responses <- f.call(http.MethodPost, budgetRaisePath, `{"dailyUsd":7}`)
	}()
	close(start)
	group.Wait()
	close(responses)
	for response := range responses {
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	}

	status := decodeBudget(t, f.call(http.MethodGet, budgetPath, ""))
	require.Equal(t, 6.0, status.DailyUSD)
	require.Equal(t, 7.0, status.EffectiveDailyUSD)
	var limitOldDaily float64
	require.NoError(t, f.auth.pool.QueryRow(t.Context(), `SELECT (metadata->'old'->>'dailyUsd')::float8 FROM audit_events WHERE action='budget.limits_updated'`).Scan(&limitOldDaily))
	require.Equal(t, budgetSeedDaily, limitOldDaily, "the update audit records the seed state it replaced")
	var raiseOldEffective float64
	require.NoError(t, f.auth.pool.QueryRow(t.Context(), `SELECT (metadata->'old'->>'effectiveDailyUsd')::float8 FROM audit_events WHERE action='budget.raised_today'`).Scan(&raiseOldEffective))
	require.Contains(t, []float64{budgetSeedDaily, 6.0}, raiseOldEffective, "the raise observes either the old or committed new base cap")
	var firstAction string
	require.NoError(t, f.auth.pool.QueryRow(t.Context(), `SELECT action FROM audit_events WHERE action IN ('budget.limits_updated', 'budget.raised_today') ORDER BY xmin::text::bigint LIMIT 1`).Scan(&firstAction))
	if firstAction == "budget.limits_updated" {
		require.Equal(t, 6.0, raiseOldEffective, "a raise after the update sees its committed cap")
	} else {
		require.Equal(t, budgetSeedDaily, raiseOldEffective, "a raise before the update sees the seed cap")
	}
}

type budgetRaiseTransition struct{ old, next float64 }

func (f *budgetFixture) budgetRaiseTransitions(t *testing.T) []budgetRaiseTransition {
	t.Helper()
	rows, err := f.auth.pool.Query(t.Context(), `SELECT (metadata->'old'->>'effectiveDailyUsd')::float8, (metadata->'new'->>'todayOverrideUsd')::float8 FROM audit_events WHERE action='budget.raised_today' ORDER BY xmin::text::bigint`)
	require.NoError(t, err)
	defer rows.Close()
	var transitions []budgetRaiseTransition
	for rows.Next() {
		var transition budgetRaiseTransition
		require.NoError(t, rows.Scan(&transition.old, &transition.next))
		transitions = append(transitions, transition)
	}
	require.NoError(t, rows.Err())
	sort.Slice(transitions, func(i, j int) bool { return transitions[i].old < transitions[j].old })
	return transitions
}

func (f *budgetFixture) installBudgetOverrideDelay(t *testing.T) {
	t.Helper()
	_, err := f.auth.pool.Exec(t.Context(), `CREATE FUNCTION pause_budget_override_write() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_sleep(0.1); RETURN NEW; END $$;
		CREATE TRIGGER pause_budget_override_write BEFORE INSERT OR UPDATE ON budget_overrides FOR EACH ROW EXECUTE FUNCTION pause_budget_override_write()`)
	require.NoError(t, err)
}
