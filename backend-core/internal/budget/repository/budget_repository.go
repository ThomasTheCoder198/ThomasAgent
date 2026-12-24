package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	budgetMutationLockName           = "core.budget.mutations:"
	budgetMutationLockHashSeed int64 = 0
)

// BudgetRepo stores the cost caps. The tenant is an explicit argument, never read from ctx: the daily check runs in an
// org's request context but the budget belongs to the platform (M4 always passes tenant.PlatformID).
type BudgetRepo interface {
	// LockMutations serializes budget writes for one tenant until the transaction ends, so a write validates and
	// audits against the last committed values. It only holds on a transaction; on the pool it is released at once.
	LockMutations(ctx context.Context, db postgres.DBTX, tenantID string) error
	// GetLimits reports found=false when the operator has not saved limits yet.
	GetLimits(ctx context.Context, db postgres.DBTX, tenantID string) (limits model.Limits, found bool, err error)
	UpsertLimits(ctx context.Context, db postgres.DBTX, tenantID string, in model.Limits, actor uuid.UUID) error
	// GetOverride returns the cap raised for the UTC date of day, or nil when there is none.
	GetOverride(ctx context.Context, db postgres.DBTX, tenantID string, day time.Time) (*float64, error)
	UpsertOverride(ctx context.Context, db postgres.DBTX, tenantID string, day time.Time, dailyUSD float64, actor uuid.UUID) error
	// GetOrgLimits reports found=false when the org has no row; a row may hold a NULL (nil) cap, which means "no cap".
	GetOrgLimits(ctx context.Context, db postgres.DBTX, tenantID string) (limits model.OrgLimits, found bool, err error)
	// UpsertOrgLimits saves an org's caps; a nil cap is stored as NULL, so a saved row without caps stays distinct from
	// no row (the config seed applies only to an org that never saved).
	UpsertOrgLimits(ctx context.Context, db postgres.DBTX, tenantID string, in model.OrgLimits, actor uuid.UUID) error
}

type budgetRepo struct{}

func NewBudgetRepo() BudgetRepo { return budgetRepo{} }

func (budgetRepo) LockMutations(ctx context.Context, db postgres.DBTX, tenantID string) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, $2))`, budgetMutationLockName+tenantID, budgetMutationLockHashSeed)
	if err != nil {
		return fmt.Errorf("lock budget mutations: %w", err)
	}
	return nil
}

func (budgetRepo) GetLimits(ctx context.Context, db postgres.DBTX, tenantID string) (model.Limits, bool, error) {
	var limits model.Limits
	found, err := scanCaps(ctx, db, tenantID, &limits.DailyUSD, &limits.RunUSD)
	if err != nil {
		return model.Limits{}, false, fmt.Errorf("get budget limits: %w", err)
	}
	return limits, found, nil
}

func (budgetRepo) UpsertLimits(ctx context.Context, db postgres.DBTX, tenantID string, in model.Limits, actor uuid.UUID) error {
	if err := upsertCaps(ctx, db, tenantID, in.DailyUSD, in.RunUSD, actor); err != nil {
		return fmt.Errorf("upsert budget limits: %w", err)
	}
	return nil
}

func (budgetRepo) GetOrgLimits(ctx context.Context, db postgres.DBTX, tenantID string) (model.OrgLimits, bool, error) {
	var limits model.OrgLimits
	found, err := scanCaps(ctx, db, tenantID, &limits.DailyUSD, &limits.RunUSD)
	if err != nil {
		return model.OrgLimits{}, false, fmt.Errorf("get org budget limits: %w", err)
	}
	return limits, found, nil
}

func (budgetRepo) UpsertOrgLimits(ctx context.Context, db postgres.DBTX, tenantID string, in model.OrgLimits, actor uuid.UUID) error {
	if err := upsertCaps(ctx, db, tenantID, in.DailyUSD, in.RunUSD, actor); err != nil {
		return fmt.Errorf("upsert org budget limits: %w", err)
	}
	return nil
}

// scanCaps reads a tenant's budget_limits row into the two targets; found is false when there is no row.
func scanCaps(ctx context.Context, db postgres.DBTX, tenantID string, daily, run any) (bool, error) {
	err := db.QueryRow(ctx, `SELECT daily_usd::float8, run_usd::float8 FROM budget_limits WHERE tenant_id = $1`, tenantID).Scan(daily, run)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// upsertCaps saves a tenant's row; a nil pointer is stored as NULL.
func upsertCaps(ctx context.Context, db postgres.DBTX, tenantID string, daily, run any, actor uuid.UUID) error {
	_, err := db.Exec(ctx, `INSERT INTO budget_limits (tenant_id, daily_usd, run_usd, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id) DO UPDATE SET daily_usd = EXCLUDED.daily_usd, run_usd = EXCLUDED.run_usd,
		updated_by = EXCLUDED.updated_by, updated_at = now()`, tenantID, daily, run, actor)
	return err
}

func (budgetRepo) GetOverride(ctx context.Context, db postgres.DBTX, tenantID string, day time.Time) (*float64, error) {
	var dailyUSD float64
	err := db.QueryRow(ctx, `SELECT daily_usd::float8 FROM budget_overrides WHERE tenant_id = $1 AND day = $2::date`, tenantID, utcDate(day)).Scan(&dailyUSD)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get budget override: %w", err)
	}
	return &dailyUSD, nil
}

func (budgetRepo) UpsertOverride(ctx context.Context, db postgres.DBTX, tenantID string, day time.Time, dailyUSD float64, actor uuid.UUID) error {
	_, err := db.Exec(ctx, `INSERT INTO budget_overrides (tenant_id, day, daily_usd, created_by) VALUES ($1, $2::date, $3, $4)
		ON CONFLICT (tenant_id, day) DO UPDATE SET daily_usd = EXCLUDED.daily_usd, created_by = EXCLUDED.created_by, created_at = now()`,
		tenantID, utcDate(day), dailyUSD, actor)
	if err != nil {
		return fmt.Errorf("upsert budget override: %w", err)
	}
	return nil
}

// utcDate is the calendar date of t in UTC (D3), passed as text so no driver time-zone rule can shift it.
func utcDate(t time.Time) string { return t.UTC().Format(time.DateOnly) }
