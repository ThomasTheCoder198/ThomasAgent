package service

import (
	"context"
	stderrors "errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type fakeBudget struct {
	err       error
	gotTenant string
	calls     int
}

func (f *fakeBudget) CheckDaily(ctx context.Context) error {
	f.calls++
	f.gotTenant, _ = tenant.ID(ctx)
	return f.err
}

func budgetErr(scope string) error {
	return errors.ErrBudgetDailyExceeded.WithDetails(map[string]any{"scope": scope, "spentUsd": 9.0, "limitUsd": 5.0})
}

type limitsFixture struct {
	limits  Limits
	limiter *fakeLimiter
	repo    *fakeKeyRepo
	budget  *fakeBudget
	key     model.Key
	now     time.Time
}

func newLimitsFixture(t *testing.T) *limitsFixture {
	t.Helper()
	f := &limitsFixture{limiter: newFakeLimiter(), budget: &fakeBudget{}, now: time.Date(2026, 11, 14, 10, 30, 0, 0, time.UTC)}
	f.repo = newFakeKeyRepo(func() time.Time { return f.now })
	f.key = model.Key{ID: uuid.New(), AgentID: uuid.New(), TenantID: testOrg, Name: "k"}
	f.limits = NewLimits(LimitsParams{
		Limiter: f.limiter, Usage: f.repo, Budget: f.budget,
		Cfg: config.MCPServerConfig{CallsPerKeyPerMinute: 2},
		Now: func() time.Time { return f.now },
	})
	return f
}

func codeAndScope(t *testing.T, err error) (errors.Code, any) {
	t.Helper()
	var app *errors.AppError
	require.True(t, stderrors.As(err, &app), "%v", err)
	return app.Code, app.Details["scope"]
}

func TestLimits_KeyRateThenKeyCapThenOrgBudget(t *testing.T) {
	f := newLimitsFixture(t)
	capUSD := 5.0
	f.key.DailyCapUSD = &capUSD
	f.repo.usage[f.key.ID] = model.KeyUsage{SpendUSD: 5}
	f.budget.err = budgetErr("org")

	// Everything is over at once: the per-minute rate answers first. The default rate is 2 per minute.
	require.ErrorIs(t, f.limits.Check(context.Background(), f.key), errors.ErrMCPBudgetExceeded, "call 1: rate fine, the cap answers")
	require.ErrorIs(t, f.limits.Check(context.Background(), f.key), errors.ErrMCPBudgetExceeded, "call 2")
	err := f.limits.Check(context.Background(), f.key)
	require.ErrorIs(t, err, errors.ErrRateLimited, "call 3 exceeds the rate and wins over cap and budget")
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.EqualValues(t, 30, app.Details["retryAfterSeconds"])

	// Rate fine: the key cap answers before the org budget, and says so in the scope.
	f.limiter.hits = map[string]int{}
	code, scope := codeAndScope(t, f.limits.Check(context.Background(), f.key))
	require.Equal(t, errors.CodeMCPBudgetExceeded, code)
	require.Equal(t, "key", scope)
	require.Zero(t, f.budget.calls, "the org budget is not read once the key cap refused")

	// Under the key cap: the org/platform budget answers, with its scope.
	f.limiter.hits = map[string]int{}
	f.repo.usage[f.key.ID] = model.KeyUsage{SpendUSD: 4.99}
	code, scope = codeAndScope(t, f.limits.Check(context.Background(), f.key))
	require.Equal(t, errors.CodeMCPBudgetExceeded, code)
	require.Equal(t, "org", scope)
	require.Equal(t, testOrg, f.budget.gotTenant, "the budget check runs in the key's tenant")
	f.limiter.hits = map[string]int{}
	f.budget.err = budgetErr("platform")
	_, scope = codeAndScope(t, f.limits.Check(context.Background(), f.key))
	require.Equal(t, "platform", scope)

	// All clear.
	f.limiter.hits = map[string]int{}
	f.budget.err = nil
	require.NoError(t, f.limits.Check(context.Background(), f.key))
}

func TestLimits_KeyRateOverridesDefaultAndIsPerKey(t *testing.T) {
	f := newLimitsFixture(t)
	one := 1
	f.key.RatePerMinute = &one
	require.NoError(t, f.limits.Check(context.Background(), f.key))
	require.ErrorIs(t, f.limits.Check(context.Background(), f.key), errors.ErrRateLimited, "the key's own rate of 1 applies, not the default 2")
	other := f.key
	other.ID = uuid.New()
	require.NoError(t, f.limits.Check(context.Background(), other), "another key has its own counter")
}

func TestLimits_CapIsMeasuredFromTheUTCDay(t *testing.T) {
	f := newLimitsFixture(t)
	f.now = time.Date(2026, 11, 14, 23, 59, 0, 0, time.FixedZone("x", 7*3600)) // 16:59 UTC
	capUSD := 1.0
	f.key.DailyCapUSD = &capUSD
	require.NoError(t, f.limits.Check(context.Background(), f.key))
	require.Equal(t, time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), f.repo.usageFrom)

	f.repo.usage[f.key.ID] = model.KeyUsage{SpendUSD: 1}
	f.limiter.hits = map[string]int{}
	err := f.limits.Check(context.Background(), f.key)
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.Equal(t, "2026-11-15T00:00:00Z", app.Details["resetsAt"])
}

func TestLimits_NoCapMeansNoUsageQuery(t *testing.T) {
	f := newLimitsFixture(t)
	require.NoError(t, f.limits.Check(context.Background(), f.key))
	require.True(t, f.repo.usageFrom.IsZero())
}

func TestLimits_OtherBudgetFailuresPassThrough(t *testing.T) {
	f := newLimitsFixture(t)
	f.budget.err = errors.ErrInternalError
	require.ErrorIs(t, f.limits.Check(context.Background(), f.key), errors.ErrInternalError)
	f.limiter.err = errors.ErrInternalError
	require.ErrorIs(t, f.limits.Check(context.Background(), f.key), errors.ErrInternalError, "a broken limiter fails closed")
}
