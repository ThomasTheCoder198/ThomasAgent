package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"

	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	keyRateLimitName = "mcp-key-minute"
	keyRateWindow    = time.Minute

	detailResetsAt = "resetsAt"
	// ScopeKey is the details.scope of MCP_BUDGET_EXCEEDED when the key's own daily cap refused; org and platform
	// scopes come from the budget service unchanged.
	ScopeKey = "key"
)

// KeyUsageReader is the key's own sum of today's ledger rows; repository.KeyRepo implements it.
type KeyUsageReader interface {
	UsageToday(ctx context.Context, db postgres.DBTX, keyIDs []uuid.UUID, since time.Time) (map[uuid.UUID]model.KeyUsage, error)
}

// PlatformBudget is the part of budget/service.BudgetService an MCP call needs: the platform and the org's daily caps.
type PlatformBudget interface {
	CheckDaily(ctx context.Context) error
}

// Limits is the gate every ask_agent call passes before a run starts.
type Limits interface {
	// Check refuses with, in this order: RATE_LIMITED (details.retryAfterSeconds) over the key's per-minute rate;
	// MCP_BUDGET_EXCEEDED with details.scope "key" over the key's daily cap; MCP_BUDGET_EXCEEDED with scope "org" or
	// "platform" over those budgets. Any other failure passes through, so a broken limiter or store fails closed.
	Check(ctx context.Context, key model.Key) error
}

type LimitsParams struct {
	DB      postgres.DBTX
	Limiter ratelimit.Limiter
	Usage   KeyUsageReader
	Budget  PlatformBudget
	Cfg     config.MCPServerConfig
	Now     func() time.Time
}

type LimitsImpl struct{ LimitsParams }

func NewLimits(params LimitsParams) Limits { return &LimitsImpl{params} }

func (l *LimitsImpl) Check(ctx context.Context, key model.Key) error {
	if err := l.checkRate(ctx, key); err != nil {
		return err
	}
	day, next := l.today()
	if err := l.checkKeyCap(ctx, key, day, next); err != nil {
		return err
	}
	// The budget service reads the org from ctx; the key's own tenant is the only one a call may spend from.
	err := l.Budget.CheckDaily(tenant.WithID(ctx, key.TenantID))
	var app *errors.AppError
	if stderrors.As(err, &app) && app.Code == errors.CodeBudgetDailyExceeded {
		scope, _ := app.Details[budgetmodel.DetailScope].(string)
		return budgetExceeded(scope, next)
	}
	return err
}

func (l *LimitsImpl) checkRate(ctx context.Context, key model.Key) error {
	maxCalls := l.Cfg.CallsPerKeyPerMinute
	if key.RatePerMinute != nil {
		maxCalls = *key.RatePerMinute
	}
	decision, err := l.Limiter.Allow(ctx, ratelimit.Limit{Name: keyRateLimitName, Max: maxCalls, Window: keyRateWindow}, key.ID.String())
	if err != nil {
		return err
	}
	if !decision.Allowed {
		return rateLimited(decision.RetryAfter)
	}
	return nil
}

func (l *LimitsImpl) checkKeyCap(ctx context.Context, key model.Key, day, next time.Time) error {
	if key.DailyCapUSD == nil {
		return nil // no cap: no query
	}
	usage, err := l.Usage.UsageToday(ctx, l.DB, []uuid.UUID{key.ID}, day)
	if err != nil {
		return errors.Normalize(err)
	}
	if usage[key.ID].SpendUSD >= *key.DailyCapUSD {
		return budgetExceeded(ScopeKey, next)
	}
	return nil
}

// budgetExceeded names the scope and when the cap starts over, never a spend figure.
func budgetExceeded(scope string, resetsAt time.Time) error {
	return errors.ErrMCPBudgetExceeded.WithDetails(map[string]any{budgetmodel.DetailScope: scope, detailResetsAt: resetsAt.Format(time.RFC3339)})
}

// today is the UTC day the clock is in and the instant it ends, the same day every budget in core uses.
func (l *LimitsImpl) today() (day, next time.Time) {
	day = utcDay(l.Now())
	return day, day.AddDate(0, 0, 1)
}

// utcDay is the start of the UTC day t falls in.
func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
