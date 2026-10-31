package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	orgA      = "org-a"
	orgB      = "org-b"
	orgNobody = "org-nobody"
	testNow   = "2026-10-21T12:00:00Z"
)

// budgetFixture is the shared fixture with the options the 6.2-5 plan tests read like a sentence.
type budgetFixture struct {
	*fixture
	admin uuid.UUID
}

type budgetOption func(*fixture)

func newBudgetFixture(t *testing.T, options ...budgetOption) *budgetFixture {
	t.Helper()
	f := newFixture(testNow)
	for _, option := range options {
		option(f)
	}
	return &budgetFixture{fixture: f, admin: testActor}
}

func ctxFor(tenantID string) context.Context { return tenant.WithID(context.Background(), tenantID) }

func platformDaily(usd float64) budgetOption {
	return func(f *fixture) {
		f.repo.limits.DailyUSD, f.repo.found = usd, true
		if f.repo.limits.RunUSD == 0 {
			f.repo.limits.RunUSD = testRunSeed
		}
	}
}

func platformRun(usd float64) budgetOption {
	return func(f *fixture) {
		f.repo.limits.RunUSD, f.repo.found = usd, true
		if f.repo.limits.DailyUSD == 0 {
			f.repo.limits.DailyUSD = testDailySeed
		}
	}
}

func orgLimitsOf(f *fixture, org string) model.OrgLimits { return f.repo.orgLimits[org] }

func setOrgLimits(f *fixture, org string, limits model.OrgLimits) {
	if f.repo.orgLimits == nil {
		f.repo.orgLimits = map[string]model.OrgLimits{}
	}
	f.repo.orgLimits[org] = limits
}

func orgDaily(org string, usd float64) budgetOption {
	return func(f *fixture) {
		limits := orgLimitsOf(f, org)
		limits.DailyUSD = &usd
		setOrgLimits(f, org, limits)
	}
}

// orgDailyOnly is a daily cap with no run cap: the case the saved row must be able to express.
func orgDailyOnly(org string, usd float64) budgetOption { return orgDaily(org, usd) }

func orgRun(org string, usd float64) budgetOption {
	return func(f *fixture) {
		limits := orgLimitsOf(f, org)
		limits.RunUSD = &usd
		setOrgLimits(f, org, limits)
	}
}

func spentAcrossTenants(usd float64) budgetOption { return func(f *fixture) { f.spend.cost = usd } }

func spentByTenant(org string, usd float64) budgetOption {
	return func(f *fixture) {
		if f.spend.byTenant == nil {
			f.spend.byTenant = map[string]float64{}
		}
		f.spend.byTenant[org] = usd
	}
}

func orgOverride(org, day string, usd float64) budgetOption {
	return func(f *fixture) {
		if f.repo.orgOverrides == nil {
			f.repo.orgOverrides = map[string]float64{}
		}
		f.repo.orgOverrides[org+"|"+day] = usd
	}
}

func withOrgSeed(daily, run float64) budgetOption {
	return func(f *fixture) {
		f.cfg.OrgDailyUSD, f.cfg.OrgRunUSD = daily, run
		f.svc = NewBudgetService(f.db, f.repo, f.spend, f.cfg, func() time.Time { return f.clock })
	}
}

func (f *budgetFixture) advanceToNextUTCMidnight() {
	now := f.clock.UTC()
	f.clock = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
}

func scopeOf(t *testing.T, err error) string {
	t.Helper()
	var appErr *errors.AppError
	require.ErrorAs(t, err, &appErr)
	scope, _ := appErr.Details["scope"].(string)
	return scope
}

func TestCheckDaily_OrgCapRefusesOnlyThatOrg(t *testing.T) {
	// platform cap 100, org A cap 1 with 1.2 spent, org B no row with 5 spent
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 1), spentByTenant(orgA, 1.2), spentByTenant(orgB, 5))
	require.ErrorIs(t, f.svc.CheckDaily(ctxFor(orgA)), errors.ErrBudgetDailyExceeded)
	require.NoError(t, f.svc.CheckDaily(ctxFor(orgB)))
}

func TestCheckDaily_PlatformCapStillAppliesToEveryOrg(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(1.00), spentAcrossTenants(1.20), orgDaily(orgB, 50)) // org B has headroom of its own
	err := f.svc.CheckDaily(ctxFor(orgB))
	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	require.Equal(t, "platform", scopeOf(t, err))
	require.Empty(t, f.spend.tenantSums, "the platform refusal comes first, so the org's spend is never read")
}

func TestCheckDaily_OrgDetailsCarryScopeOrg(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 1.00), spentByTenant(orgA, 1.20))
	err := f.svc.CheckDaily(ctxFor(orgA))
	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	require.Equal(t, "org", scopeOf(t, err))
	var appErr *errors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, 1.2, appErr.Details["spentUsd"], "the org's own spend, not the platform total")
	require.Equal(t, 1.0, appErr.Details["limitUsd"])
	require.Equal(t, "2026-10-22T00:00:00Z", appErr.Details["resetsAt"])
}

func TestCheckDaily_APlatformRefusalNamesTheScopeToo(t *testing.T) {
	f := newBudgetFixture(t, spentAcrossTenants(testDailySeed))
	require.Equal(t, "platform", scopeOf(t, f.svc.CheckDaily(ctxFor(orgA))))
}

// The org's spend counts toward the platform total, so an org inside its own cap is still stopped by the platform's.
func TestCheckDaily_OrgBelowItsCapIsStillStoppedByThePlatformTotal(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(2), orgDaily(orgA, 10), spentByTenant(orgA, 1), spentByTenant(orgB, 1))
	require.Equal(t, "platform", scopeOf(t, f.svc.CheckDaily(ctxFor(orgA))))
}

func TestCheckDaily_OrgOverrideRaisesTheOrgCapForToday(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 1), spentByTenant(orgA, 1.2), orgOverride(orgA, "2026-10-21", 3))
	require.NoError(t, f.svc.CheckDaily(ctxFor(orgA)))
	f.clock = at("2026-10-22T00:00:00Z")
	require.ErrorIs(t, f.svc.CheckDaily(ctxFor(orgA)), errors.ErrBudgetDailyExceeded, "yesterday's override no longer applies")
}

// Review focus 5: "no org cap" in each of its three spellings never refuses, whatever the org has spent.
func TestCheckDaily_NoOrgCapMeansNoOrgRefusal(t *testing.T) {
	for name, options := range map[string][]budgetOption{
		"no row at all":      {},
		"a row without caps": {func(f *fixture) { setOrgLimits(f, orgA, model.OrgLimits{}) }},
		"only a run cap":     {orgRun(orgA, 0.01)},
	} {
		t.Run(name, func(t *testing.T) {
			f := newBudgetFixture(t, append([]budgetOption{platformDaily(1000), spentByTenant(orgA, 500)}, options...)...)
			require.NoError(t, f.svc.CheckDaily(ctxFor(orgA)))
		})
	}
}

func TestCheckDaily_WithoutAnOrgCapTheOrgSpendIsNeverQueried(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100))
	require.NoError(t, f.svc.CheckDaily(ctxFor(orgA)))
	require.Equal(t, []string{orgA}, f.repo.orgReads, "one cheap limits read, no override and no spend sum")
	require.Empty(t, f.spend.tenantSums)
}

func TestCheckDaily_APlatformTenantContextHasNoOrgCap(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100))
	require.NoError(t, f.svc.CheckDaily(ctxFor(tenant.PlatformID)))
	require.Empty(t, f.repo.orgReads, "the platform's own row is not an org row")
}

func TestCheckDaily_NoTenantInContextFailsClosed(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100))
	require.ErrorIs(t, f.svc.CheckDaily(context.Background()), errors.ErrMissingTenant)
}

func TestRunCapUSD_IsTheSmallerOfPlatformAndOrg(t *testing.T) {
	f := newBudgetFixture(t, platformRun(5.00), orgRun(orgA, 2.00), orgRun(orgB, 9.00))
	capA, err := f.svc.RunCapUSD(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, 2.00, capA, 1e-9) // org smaller
	capB, err := f.svc.RunCapUSD(ctxFor(orgB))
	require.NoError(t, err)
	require.InDelta(t, 5.00, capB, 1e-9) // platform smaller
}

func TestRunCapUSD_NoOrgRowMeansPlatformCapOnly(t *testing.T) {
	f := newBudgetFixture(t, platformRun(5.00), orgDailyOnly(orgA, 3.00)) // org A has a daily cap and no run cap
	capA, err := f.svc.RunCapUSD(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, 5.00, capA, 1e-9)
	capNobody, err := f.svc.RunCapUSD(ctxFor(orgNobody)) // no row at all: never "zero budget"
	require.NoError(t, err)
	require.InDelta(t, 5.00, capNobody, 1e-9)
}

func TestRunCapUSD_NoTenantInContextFailsClosed(t *testing.T) {
	f := newBudgetFixture(t, platformRun(5))
	_, err := f.svc.RunCapUSD(context.Background())
	require.ErrorIs(t, err, errors.ErrMissingTenant)
}

func TestOrgSeed_AppliesOnlyWhenSetAndOnlyUntilTheOrgSavesLimits(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), withOrgSeed(2, 0.5), spentByTenant(orgA, 2.5), spentByTenant(orgB, 0))
	err := f.svc.CheckDaily(ctxFor(orgA))
	require.Equal(t, "org", scopeOf(t, err), "no row: the seed is the org cap")
	runCap, err := f.svc.RunCapUSD(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, 0.5, runCap, 1e-9)

	st, err := f.svc.OrgStatus(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, 2, *st.Limits.DailyUSD, 1e-9, "Status reports the seed in force")

	_, err = f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{}) // the org clears its caps
	require.NoError(t, err)
	require.NoError(t, f.svc.CheckDaily(ctxFor(orgA)), "a saved row, even an empty one, replaces the seed")
	runCap, err = f.svc.RunCapUSD(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, f.cfg.RunUSD, runCap, 1e-9)
}

func TestOrgSeed_ZeroLeavesNoOrgCap(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), withOrgSeed(0, 0), spentByTenant(orgA, 99))
	st, err := f.svc.OrgStatus(ctxFor(orgA))
	require.NoError(t, err)
	require.Nil(t, st.Limits.DailyUSD)
	require.Nil(t, st.Limits.RunUSD)
	require.Nil(t, st.EffectiveDailyUSD)
	require.NoError(t, f.svc.CheckDaily(ctxFor(orgA)))
}

func TestOrgStatus_ShowsOnlyThatOrgsSpendAndLimits(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 4), orgRun(orgA, 1), spentByTenant(orgA, 1.5), spentByTenant(orgB, 7))
	st, err := f.svc.OrgStatus(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, 1.5, st.SpentTodayUSD, 1e-9, "org B's 7 is not in org A's status")
	require.InDelta(t, 4, *st.EffectiveDailyUSD, 1e-9)
	require.Nil(t, st.TodayOverrideUSD)
	require.Equal(t, at("2026-10-22T00:00:00Z"), st.ResetsAt)

	other, err := f.svc.OrgStatus(ctxFor(orgB))
	require.NoError(t, err)
	require.InDelta(t, 7, other.SpentTodayUSD, 1e-9)
	require.Nil(t, other.Limits.DailyUSD)
	require.Nil(t, other.EffectiveDailyUSD)
}

func TestUpdateOrgLimits_NilClearsAndZeroIsRejected(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 2.00))
	zero := 0.0
	_, err := f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{DailyUSD: &zero})
	require.ErrorIs(t, err, errors.ErrValidationFailed) // 0 is invalid
	require.Equal(t, "dailyUsd", fieldOf(t, err))
	tooBig := f.cfg.MaxUSD + 0.01
	_, err = f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{DailyUSD: &tooBig})
	require.ErrorIs(t, err, errors.ErrValidationFailed) // above CORE_BUDGET_MAX_USD
	_, err = f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{RunUSD: &zero})
	require.Equal(t, "runUsd", fieldOf(t, err))
	require.Empty(t, f.repo.orgWrites, "a rejected request writes nothing")

	st, err := f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{}) // nil fields clear
	require.NoError(t, err)
	require.Nil(t, st.Limits.DailyUSD)
	require.NoError(t, f.svc.CheckDaily(ctxFor(orgA))) // cleared = no org cap again
}

func TestUpdateOrgLimits_RoundsToTheColumnScale(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100))
	daily, run := 1.23456789, 0.5
	st, err := f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{DailyUSD: &daily, RunUSD: &run})
	require.NoError(t, err)
	require.InDelta(t, 1.234568, *st.Limits.DailyUSD, 1e-9)
	require.InDelta(t, 0.5, *st.Limits.RunUSD, 1e-9)
}

// Tenancy: a write lands on the tenant of ctx only, takes that tenant's lock, and leaves the platform row alone.
func TestUpdateOrgLimits_WritesOnlyTheCallersOrgAndAuditsIt(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgB, 9))
	daily := 2.0
	_, err := f.svc.UpdateOrgLimits(ctxFor(orgA), f.admin, model.OrgLimits{DailyUSD: &daily})
	require.NoError(t, err)

	require.Equal(t, []string{orgA}, f.repo.orgWrites)
	require.InDelta(t, 9, *f.repo.orgLimits[orgB].DailyUSD, 1e-9, "org B untouched")
	require.Equal(t, model.Limits{DailyUSD: 100, RunUSD: testRunSeed}, f.repo.limits, "the platform row untouched")
	require.Contains(t, f.repo.tenants, orgA, "the mutation lock is the org's")
	require.NotContains(t, f.repo.tenants, tenant.PlatformID)

	tx := f.db.tx
	require.True(t, tx.committed)
	require.Len(t, tx.audits, 1)
	event := tx.audits[0]
	require.Equal(t, "budget.org_limits_updated", event.action)
	require.Equal(t, orgA, event.tenant, "the audit row belongs to the org, not the platform")
	require.Equal(t, orgA, event.targetID)
	require.Equal(t, f.admin.String(), event.actor)
	require.Equal(t, map[string]any{"dailyUsd": 2.0, "runUsd": nil}, event.metadata["new"])
	require.Equal(t, map[string]any{"dailyUsd": nil, "runUsd": nil}, event.metadata["old"])
}

func TestOrgBudgetWrites_AreRefusedForThePlatformTenant(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100))
	daily := 1.0
	_, err := f.svc.UpdateOrgLimits(ctxFor(tenant.PlatformID), f.admin, model.OrgLimits{DailyUSD: &daily})
	require.ErrorIs(t, err, errors.ErrNotFound, "the platform row is the platform's, never an org's")
	_, err = f.svc.RaiseOrgToday(ctxFor(tenant.PlatformID), f.admin, 5)
	require.ErrorIs(t, err, errors.ErrNotFound)
	_, err = f.svc.OrgStatus(ctxFor(tenant.PlatformID))
	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Empty(t, f.repo.orgWrites)
	require.Equal(t, model.Limits{DailyUSD: 100, RunUSD: testRunSeed}, f.repo.limits)
}

func TestOrgBudget_WithoutATenantFailsClosed(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100))
	_, err := f.svc.OrgStatus(context.Background())
	require.ErrorIs(t, err, errors.ErrMissingTenant)
	_, err = f.svc.UpdateOrgLimits(context.Background(), f.admin, model.OrgLimits{})
	require.ErrorIs(t, err, errors.ErrMissingTenant)
	_, err = f.svc.RaiseOrgToday(context.Background(), f.admin, 5)
	require.ErrorIs(t, err, errors.ErrMissingTenant)
}

func TestRaiseOrgToday_MustExceedTheOrgCapAndExpiresAtUTCMidnight(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 1.00))
	_, err := f.svc.RaiseOrgToday(ctxFor(orgA), f.admin, 1.00)
	require.ErrorIs(t, err, errors.ErrValidationFailed) // must exceed the cap, not equal it
	st, err := f.svc.RaiseOrgToday(ctxFor(orgA), f.admin, 2.00)
	require.NoError(t, err)
	require.InDelta(t, 2.00, *st.EffectiveDailyUSD, 1e-9)
	f.advanceToNextUTCMidnight()
	st, err = f.svc.OrgStatus(ctxFor(orgA))
	require.NoError(t, err)
	require.InDelta(t, 1.00, *st.EffectiveDailyUSD, 1e-9) // the override expired with the UTC day
}

func TestRaiseOrgToday_NeedsADailyCapToRaise(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgRun(orgA, 1))
	_, err := f.svc.RaiseOrgToday(ctxFor(orgA), f.admin, 5)
	require.Equal(t, "dailyUsd", fieldOf(t, err), "an org with no daily cap has nothing to raise")
	require.Empty(t, f.repo.orgOverrides)
}

func TestRaiseOrgToday_WritesOnlyTheCallersOrgAndAuditsIt(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 1), orgDaily(orgB, 1))
	_, err := f.svc.RaiseOrgToday(ctxFor(orgA), f.admin, 3)
	require.NoError(t, err)
	require.Equal(t, []string{orgA}, f.repo.orgWrites)
	require.Equal(t, map[string]float64{orgA + "|2026-10-21": 3}, f.repo.orgOverrides)
	require.Empty(t, f.repo.overrides, "the platform override is untouched")
	event := f.db.tx.audits[0]
	require.Equal(t, "budget.org_raised_today", event.action)
	require.Equal(t, orgA, event.tenant)
	require.Equal(t, "2026-10-21", event.metadata["day"])
	require.Equal(t, map[string]any{"todayOverrideUsd": 3.0}, event.metadata["new"])

	other, err := f.svc.OrgStatus(ctxFor(orgB))
	require.NoError(t, err)
	require.Nil(t, other.TodayOverrideUSD, "org B did not get org A's raise")
}

func TestOrgWrites_LockBeforeReadingState(t *testing.T) {
	f := newBudgetFixture(t, platformDaily(100), orgDaily(orgA, 1))
	_, err := f.svc.RaiseOrgToday(ctxFor(orgA), f.admin, 3)
	require.NoError(t, err)
	require.Equal(t, []string{"lock"}, f.repo.operations[:1])
	require.Same(t, f.db.tx, f.repo.writeDBs[0], "the lock uses the service transaction")
}
