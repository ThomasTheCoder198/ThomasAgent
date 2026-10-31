package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	testDailySeed = 5.0
	testRunSeed   = 0.5
	testMaxUSD    = 1000.0
)

var testActor = uuid.MustParse("3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21")

func at(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}

// fakeRepo keeps limits and overrides in memory and remembers which DBTX each write used.
type fakeRepo struct {
	limits      model.Limits
	found       bool
	overrides   map[string]float64
	tenants     []string
	writeDBs    []postgres.DBTX
	upsertedFor []string
	operations  []string

	// Org rows live apart from the platform fields above: the platform tests assert every platform read and write used
	// tenant.PlatformID, and org reads are a different method with a different tenant.
	orgLimits    map[string]model.OrgLimits
	orgOverrides map[string]float64
	orgReads     []string
	orgWrites    []string
}

func (f *fakeRepo) LockMutations(_ context.Context, db postgres.DBTX, tenantID string) error {
	f.tenants = append(f.tenants, tenantID)
	f.writeDBs = append(f.writeDBs, db)
	f.operations = append(f.operations, "lock")
	return nil
}

func (f *fakeRepo) GetLimits(_ context.Context, _ postgres.DBTX, tenantID string) (model.Limits, bool, error) {
	f.tenants = append(f.tenants, tenantID)
	f.operations = append(f.operations, "limits")
	return f.limits, f.found, nil
}

func (f *fakeRepo) UpsertLimits(_ context.Context, db postgres.DBTX, tenantID string, in model.Limits, _ uuid.UUID) error {
	f.tenants = append(f.tenants, tenantID)
	f.writeDBs = append(f.writeDBs, db)
	f.limits, f.found = in, true
	return nil
}

func (f *fakeRepo) GetOrgLimits(_ context.Context, _ postgres.DBTX, tenantID string) (model.OrgLimits, bool, error) {
	f.orgReads = append(f.orgReads, tenantID)
	limits, ok := f.orgLimits[tenantID]
	return limits, ok, nil
}

func (f *fakeRepo) UpsertOrgLimits(_ context.Context, db postgres.DBTX, tenantID string, in model.OrgLimits, _ uuid.UUID) error {
	f.orgWrites = append(f.orgWrites, tenantID)
	f.writeDBs = append(f.writeDBs, db)
	if f.orgLimits == nil {
		f.orgLimits = map[string]model.OrgLimits{}
	}
	f.orgLimits[tenantID] = in
	return nil
}

func (f *fakeRepo) GetOverride(_ context.Context, _ postgres.DBTX, tenantID string, day time.Time) (*float64, error) {
	if tenantID != tenant.PlatformID {
		f.orgReads = append(f.orgReads, tenantID)
		if value, ok := f.orgOverrides[tenantID+"|"+day.UTC().Format(time.DateOnly)]; ok {
			return &value, nil
		}
		return nil, nil
	}
	f.tenants = append(f.tenants, tenantID)
	f.operations = append(f.operations, "override")
	if value, ok := f.overrides[day.UTC().Format(time.DateOnly)]; ok {
		return &value, nil
	}
	return nil, nil
}

func (f *fakeRepo) UpsertOverride(_ context.Context, db postgres.DBTX, tenantID string, day time.Time, dailyUSD float64, _ uuid.UUID) error {
	if tenantID != tenant.PlatformID {
		f.orgWrites = append(f.orgWrites, tenantID)
		f.writeDBs = append(f.writeDBs, db)
		if f.orgOverrides == nil {
			f.orgOverrides = map[string]float64{}
		}
		f.orgOverrides[tenantID+"|"+day.UTC().Format(time.DateOnly)] = dailyUSD
		return nil
	}
	f.tenants = append(f.tenants, tenantID)
	f.writeDBs = append(f.writeDBs, db)
	key := day.UTC().Format(time.DateOnly)
	f.overrides[key] = dailyUSD
	f.upsertedFor = append(f.upsertedFor, key)
	return nil
}

type fakeSpend struct {
	cost     float64
	unpriced int64
	from, to time.Time
	// byTenant is each tenant's own spend: SumCostForTenant reads one entry, SumCostAcrossTenants adds them all to cost.
	byTenant   map[string]float64
	tenantSums []string
}

func (f *fakeSpend) SumCostAcrossTenants(_ context.Context, _ postgres.DBTX, from, to time.Time) (float64, int64, error) {
	f.from, f.to = from, to
	total := f.cost
	for _, spent := range f.byTenant {
		total += spent
	}
	return total, f.unpriced, nil
}

func (f *fakeSpend) SumCostForTenant(_ context.Context, _ postgres.DBTX, tenantID string, from, to time.Time) (float64, int64, error) {
	f.tenantSums = append(f.tenantSums, tenantID)
	f.from, f.to = from, to
	return f.byTenant[tenantID], 0, nil
}

// fakeDB opens fakeTx values; the embedded interface stays nil because the fake repo and spend reader ignore it.
type fakeDB struct {
	postgres.DBTX
	tx *fakeTx
}

func (f *fakeDB) Begin(context.Context) (pgx.Tx, error) {
	f.tx = &fakeTx{}
	return f.tx, nil
}

type auditRow struct {
	tenant, actor, action, targetType, targetID string
	metadata                                    map[string]any
}

// fakeTx records the audit INSERTs (args: tenant, actor, action, target type, target id, metadata, request id).
type fakeTx struct {
	pgx.Tx
	audits    []auditRow
	committed bool
}

func (f *fakeTx) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	var metadata map[string]any
	if err := json.Unmarshal(args[5].([]byte), &metadata); err != nil {
		return pgconn.CommandTag{}, err
	}
	f.audits = append(f.audits, auditRow{tenant: args[0].(string), actor: args[1].(string), action: args[2].(string),
		targetType: args[3].(string), targetID: args[4].(string), metadata: metadata})
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (f *fakeTx) Commit(context.Context) error   { f.committed = true; return nil }
func (f *fakeTx) Rollback(context.Context) error { return nil }

type fixture struct {
	svc   BudgetService
	repo  *fakeRepo
	spend *fakeSpend
	db    *fakeDB
	clock time.Time
	cfg   config.BudgetConfig
}

func newFixture(now string) *fixture {
	f := &fixture{repo: &fakeRepo{overrides: map[string]float64{}}, spend: &fakeSpend{}, db: &fakeDB{}, clock: at(now)}
	f.cfg = config.BudgetConfig{DailyUSD: testDailySeed, RunUSD: testRunSeed, MaxUSD: testMaxUSD}
	f.svc = NewBudgetService(f.db, f.repo, f.spend, f.cfg, func() time.Time { return f.clock })
	return f
}

// orgContext is the context of a chat request: the daily check runs in an org's tenant but reads the platform budget.
func orgContext() context.Context { return tenant.WithID(context.Background(), "org-1") }

func fieldOf(t *testing.T, err error) string {
	t.Helper()
	var appErr *errors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, errors.CodeValidationFailed, appErr.Code)
	fields := appErr.Details["fields"].([]map[string]string)
	return fields[0]["field"]
}

func TestBudgetService_SeedsFromConfigWhenNoRow(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	status, err := f.svc.Status(orgContext())
	require.NoError(t, err)
	require.Equal(t, testDailySeed, status.DailyUSD)
	require.Equal(t, testRunSeed, status.RunUSD)
	require.Equal(t, testDailySeed, status.EffectiveDailyUSD)
	require.Nil(t, status.TodayOverrideUSD)
	runCap, err := f.svc.RunCapUSD(orgContext())
	require.NoError(t, err)
	require.Equal(t, testRunSeed, runCap)
	require.NotEmpty(t, f.repo.tenants)
	for _, tenantID := range f.repo.tenants {
		require.Equal(t, tenant.PlatformID, tenantID, "budget rows are always the platform's, whatever the request tenant")
	}
}

func TestBudgetService_DayBoundaryIsUTC(t *testing.T) {
	f := newFixture("2026-10-21T23:59:59Z")
	f.repo.overrides["2026-10-21"] = 8
	f.spend.cost, f.spend.unpriced = 4.2, 3

	status, err := f.svc.Status(orgContext())
	require.NoError(t, err)
	require.Equal(t, at("2026-10-21T00:00:00Z"), f.spend.from)
	require.Equal(t, at("2026-10-22T00:00:00Z"), f.spend.to)
	require.Equal(t, at("2026-10-22T00:00:00Z"), status.ResetsAt)
	require.Equal(t, 4.2, status.SpentTodayUSD)
	require.EqualValues(t, 3, status.UnpricedCallsToday)
	require.NotNil(t, status.TodayOverrideUSD)
	require.Equal(t, 8.0, status.EffectiveDailyUSD)

	f.clock = at("2026-10-22T00:00:00Z")
	status, err = f.svc.Status(orgContext())
	require.NoError(t, err)
	require.Equal(t, at("2026-10-22T00:00:00Z"), f.spend.from)
	require.Equal(t, at("2026-10-23T00:00:00Z"), f.spend.to)
	require.Equal(t, at("2026-10-23T00:00:00Z"), status.ResetsAt)
	require.Nil(t, status.TodayOverrideUSD, "yesterday's override no longer applies")
	require.Equal(t, testDailySeed, status.EffectiveDailyUSD)
}

func TestBudgetService_DayBoundaryUsesUTCForAnyClockZone(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	f.clock = time.Date(2026, 10, 22, 6, 30, 0, 0, time.FixedZone("UTC+7", 7*60*60)) // 2026-10-21T23:30Z
	status, err := f.svc.Status(orgContext())
	require.NoError(t, err)
	require.Equal(t, at("2026-10-21T00:00:00Z"), f.spend.from)
	require.Equal(t, at("2026-10-22T00:00:00Z"), status.ResetsAt)
}

func TestBudgetService_CheckDailyRefusesAtOrOverCap(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	f.spend.cost = 5.00
	err := f.svc.CheckDaily(orgContext())
	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	var appErr *errors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 5.0, appErr.Details["spentUsd"])
	require.Equal(t, 5.0, appErr.Details["limitUsd"])
	require.Equal(t, "2026-10-22T00:00:00Z", appErr.Details["resetsAt"])

	f.spend.cost = 4.99
	require.NoError(t, f.svc.CheckDaily(orgContext()))
}

func TestBudgetService_OverrideRaisesEffectiveCap(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	f.repo.overrides["2026-10-21"] = 8
	f.spend.cost = 5.5
	status, err := f.svc.Status(orgContext())
	require.NoError(t, err)
	require.Equal(t, 8.0, status.EffectiveDailyUSD)
	require.Equal(t, testDailySeed, status.DailyUSD)
	require.NoError(t, f.svc.CheckDaily(orgContext()))
}

func TestBudgetService_RaisedBaseCapWinsOverSmallerOverride(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	f.repo.overrides["2026-10-21"] = 8
	f.repo.limits, f.repo.found = model.Limits{DailyUSD: 20, RunUSD: 1}, true
	status, err := f.svc.Status(orgContext())
	require.NoError(t, err)
	require.Equal(t, 20.0, status.EffectiveDailyUSD, "an override only ever raises the cap")
}

func TestBudgetService_RaiseTodayMustExceedEffective(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	_, err := f.svc.RaiseToday(orgContext(), testActor, 5)
	require.Equal(t, "dailyUsd", fieldOf(t, err))
	require.Empty(t, f.repo.upsertedFor)

	status, err := f.svc.RaiseToday(orgContext(), testActor, 7)
	require.NoError(t, err)
	require.Equal(t, []string{"2026-10-21"}, f.repo.upsertedFor)
	require.Equal(t, 7.0, status.EffectiveDailyUSD)
	require.NotNil(t, status.TodayOverrideUSD)
	require.Equal(t, 7.0, *status.TodayOverrideUSD)

	_, err = f.svc.RaiseToday(orgContext(), testActor, 7)
	require.Equal(t, "dailyUsd", fieldOf(t, err), "a second raise must beat the override already in force")
}

func TestBudgetService_LimitsValidated(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	for _, tc := range []struct {
		name  string
		in    model.Limits
		field string
	}{
		{"zero daily", model.Limits{DailyUSD: 0, RunUSD: 1}, "dailyUsd"},
		{"negative daily", model.Limits{DailyUSD: -1, RunUSD: 1}, "dailyUsd"},
		{"daily over max", model.Limits{DailyUSD: testMaxUSD + 1, RunUSD: 1}, "dailyUsd"},
		{"daily rounds to zero", model.Limits{DailyUSD: 0.0000004, RunUSD: 1}, "dailyUsd"},
		{"zero run", model.Limits{DailyUSD: 5, RunUSD: 0}, "runUsd"},
		{"negative run", model.Limits{DailyUSD: 5, RunUSD: -0.1}, "runUsd"},
		{"run over max", model.Limits{DailyUSD: 5, RunUSD: testMaxUSD + 1}, "runUsd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.UpdateLimits(orgContext(), testActor, tc.in)
			require.Equal(t, tc.field, fieldOf(t, err))
		})
	}
	require.Empty(t, f.repo.writeDBs, "a rejected request writes nothing")

	_, err := f.svc.UpdateLimits(orgContext(), testActor, model.Limits{DailyUSD: testMaxUSD, RunUSD: testMaxUSD})
	require.NoError(t, err, "the maximum itself is allowed")

	for _, value := range []float64{0, -1, testMaxUSD + 1} {
		_, err := f.svc.RaiseToday(orgContext(), testActor, value)
		require.Equal(t, "dailyUsd", fieldOf(t, err))
	}
}

func TestBudgetService_UpdatesAreAudited(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")

	status, err := f.svc.UpdateLimits(orgContext(), testActor, model.Limits{DailyUSD: 6, RunUSD: 0.4})
	require.NoError(t, err)
	require.Equal(t, 6.0, status.DailyUSD)
	tx := f.db.tx
	require.True(t, tx.committed)
	require.Len(t, tx.audits, 1)
	require.Len(t, f.repo.writeDBs, 2)
	require.Same(t, tx, f.repo.writeDBs[0], "the mutation lock and write use the same transaction")
	require.Same(t, tx, f.repo.writeDBs[1], "the write and its audit event share one transaction")
	limitsEvent := tx.audits[0]
	require.Equal(t, "budget.limits_updated", limitsEvent.action)
	require.Equal(t, testActor.String(), limitsEvent.actor)
	require.Equal(t, tenant.PlatformID, limitsEvent.tenant, "the audit row is the platform's even from an org context")
	require.Equal(t, map[string]any{"dailyUsd": testDailySeed, "runUsd": testRunSeed}, limitsEvent.metadata["old"])
	require.Equal(t, map[string]any{"dailyUsd": 6.0, "runUsd": 0.4}, limitsEvent.metadata["new"])

	_, err = f.svc.RaiseToday(orgContext(), testActor, 9)
	require.NoError(t, err)
	tx = f.db.tx
	require.True(t, tx.committed)
	require.Len(t, tx.audits, 1)
	require.Same(t, tx, f.repo.writeDBs[2])
	raiseEvent := tx.audits[0]
	require.Equal(t, "budget.raised_today", raiseEvent.action)
	require.Equal(t, testActor.String(), raiseEvent.actor)
	require.Equal(t, "2026-10-21", raiseEvent.metadata["day"])
	require.Equal(t, map[string]any{"effectiveDailyUsd": 6.0, "todayOverrideUsd": nil}, raiseEvent.metadata["old"])
	require.Equal(t, map[string]any{"todayOverrideUsd": 9.0}, raiseEvent.metadata["new"])
}

func TestBudgetService_MutationsLockBeforeReadingState(t *testing.T) {
	f := newFixture("2026-10-21T12:00:00Z")
	_, err := f.svc.UpdateLimits(orgContext(), testActor, model.Limits{DailyUSD: 6, RunUSD: 0.4})
	require.NoError(t, err)
	require.Equal(t, []string{"lock", "limits"}, f.repo.operations[:2])
	require.Same(t, f.db.tx, f.repo.writeDBs[0], "the mutation lock must use the service transaction")

	f.repo.operations = nil
	_, err = f.svc.RaiseToday(orgContext(), testActor, 7)
	require.NoError(t, err)
	require.Equal(t, []string{"lock", "limits", "override"}, f.repo.operations[:3])
	require.Same(t, f.db.tx, f.repo.writeDBs[2], "the mutation lock must use the service transaction")
}
