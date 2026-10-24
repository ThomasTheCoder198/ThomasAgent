package service

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// BudgetService owns the platform's cost caps (index R1): the daily cap and the run cap, an override that raises
// today's cap, and the spend read from the ledger. The budget is always the platform tenant's, whatever tenant the
// calling request runs in.
type BudgetService interface {
	// Status returns the limits, today's override, the spend since 00:00 UTC and the next reset.
	Status(ctx context.Context) (model.Status, error)
	UpdateLimits(ctx context.Context, actor uuid.UUID, in model.Limits) (model.Status, error)
	// RaiseToday stores an override for the current UTC day; it must exceed the cap now in force.
	RaiseToday(ctx context.Context, actor uuid.UUID, dailyUSD float64) (model.Status, error)
	// CheckDaily refuses a new run once today's spend has reached the effective cap (BUDGET_DAILY_EXCEEDED).
	CheckDaily(ctx context.Context) error
	RunCapUSD(ctx context.Context) (float64, error)
}

// SpendReader is declared here, where it is consumed.
type SpendReader interface {
	// SumCostAcrossTenants sums cost_usd (NULL as 0) and counts NULL-cost rows in [from, to).
	SumCostAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time) (costUSD float64, unpriced int64, err error)
}

type BudgetServiceImpl struct {
	db    postgres.TransactionDB
	repo  repository.BudgetRepo
	spend SpendReader
	cfg   config.BudgetConfig
	now   func() time.Time
}

func NewBudgetService(db postgres.TransactionDB, repo repository.BudgetRepo, spend SpendReader, cfg config.BudgetConfig, now func() time.Time) BudgetService {
	return &BudgetServiceImpl{db: db, repo: repo, spend: spend, cfg: cfg, now: now}
}

func (s *BudgetServiceImpl) Status(ctx context.Context) (model.Status, error) {
	return s.status(ctx, s.db)
}

func (s *BudgetServiceImpl) UpdateLimits(ctx context.Context, actor uuid.UUID, in model.Limits) (model.Status, error) {
	daily, err := s.validCap(in.DailyUSD, fieldDailyUSD)
	if err != nil {
		return model.Status{}, err
	}
	run, err := s.validCap(in.RunUSD, fieldRunUSD)
	if err != nil {
		return model.Status{}, err
	}
	next := model.Limits{DailyUSD: daily, RunUSD: run}
	err = postgres.WithTransaction(ctx, s.db, func(tx pgx.Tx) error {
		if err := s.repo.LockMutations(ctx, tx, tenant.PlatformID); err != nil {
			return err
		}
		old, err := s.limits(ctx, tx)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertLimits(ctx, tx, tenant.PlatformID, next, actor); err != nil {
			return err
		}
		return audit.Record(platformContext(ctx), tx, audit.Event{Actor: actor.String(), Action: auditActionLimitsUpdated,
			TargetType: auditTargetBudget, TargetID: tenant.PlatformID,
			Metadata: map[string]any{auditMetaOld: limitsMetadata(old), auditMetaNew: limitsMetadata(next)}})
	})
	if err != nil {
		return model.Status{}, err
	}
	return s.Status(ctx)
}

func (s *BudgetServiceImpl) RaiseToday(ctx context.Context, actor uuid.UUID, dailyUSD float64) (model.Status, error) {
	raised, err := s.validCap(dailyUSD, fieldDailyUSD)
	if err != nil {
		return model.Status{}, err
	}
	err = postgres.WithTransaction(ctx, s.db, func(tx pgx.Tx) error {
		if err := s.repo.LockMutations(ctx, tx, tenant.PlatformID); err != nil {
			return err
		}
		// The day is read after the lock: a raise that waited across 00:00 UTC belongs to the new day.
		day, _ := s.today()
		limits, err := s.limits(ctx, tx)
		if err != nil {
			return err
		}
		override, err := s.repo.GetOverride(ctx, tx, tenant.PlatformID, day)
		if err != nil {
			return err
		}
		effective := effectiveDaily(limits, override)
		if raised <= effective {
			return errors.FieldError(fieldDailyUSD, errors.FieldCodeInvalid)
		}
		if err := s.repo.UpsertOverride(ctx, tx, tenant.PlatformID, day, raised, actor); err != nil {
			return err
		}
		return audit.Record(platformContext(ctx), tx, audit.Event{Actor: actor.String(), Action: auditActionRaisedToday,
			TargetType: auditTargetBudget, TargetID: tenant.PlatformID, Metadata: map[string]any{
				auditMetaDay: day.Format(time.DateOnly),
				auditMetaOld: map[string]any{auditMetaEffective: effective, auditMetaOverride: override},
				auditMetaNew: map[string]any{auditMetaOverride: raised},
			}})
	})
	if err != nil {
		return model.Status{}, err
	}
	return s.Status(ctx)
}

func (s *BudgetServiceImpl) CheckDaily(ctx context.Context) error {
	status, err := s.Status(ctx)
	if err != nil {
		return err
	}
	if status.SpentTodayUSD < status.EffectiveDailyUSD {
		return nil
	}
	return errors.ErrBudgetDailyExceeded.WithDetails(map[string]any{
		detailSpentUSD: status.SpentTodayUSD,
		detailLimitUSD: status.EffectiveDailyUSD,
		detailResetsAt: status.ResetsAt.Format(time.RFC3339),
	})
}

func (s *BudgetServiceImpl) RunCapUSD(ctx context.Context) (float64, error) {
	limits, err := s.limits(ctx, s.db)
	if err != nil {
		return 0, err
	}
	return limits.RunUSD, nil
}

func (s *BudgetServiceImpl) status(ctx context.Context, db postgres.DBTX) (model.Status, error) {
	limits, err := s.limits(ctx, db)
	if err != nil {
		return model.Status{}, err
	}
	day, next := s.today()
	override, err := s.repo.GetOverride(ctx, db, tenant.PlatformID, day)
	if err != nil {
		return model.Status{}, err
	}
	spent, unpriced, err := s.spend.SumCostAcrossTenants(ctx, db, day, next)
	if err != nil {
		return model.Status{}, err
	}
	return model.Status{Limits: limits, TodayOverrideUSD: override, EffectiveDailyUSD: effectiveDaily(limits, override),
		SpentTodayUSD: spent, UnpricedCallsToday: unpriced, ResetsAt: next}, nil
}

// limits is the saved row, or the typed-config seed until the operator saves one (D4).
func (s *BudgetServiceImpl) limits(ctx context.Context, db postgres.DBTX) (model.Limits, error) {
	limits, found, err := s.repo.GetLimits(ctx, db, tenant.PlatformID)
	if err != nil {
		return model.Limits{}, err
	}
	if !found {
		return model.Limits{DailyUSD: s.cfg.DailyUSD, RunUSD: s.cfg.RunUSD}, nil
	}
	return limits, nil
}

// today returns the UTC day the clock is in and the instant it ends (D3), whatever zone the injected clock reports.
func (s *BudgetServiceImpl) today() (day, next time.Time) {
	now := s.now().UTC()
	day = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return day, day.AddDate(0, 0, 1)
}

// validCap rounds to the column scale first, so a value that would be stored as 0 is refused here and not by the CHECK.
func (s *BudgetServiceImpl) validCap(value float64, field string) (float64, error) {
	rounded := math.Round(value*model.USDScale) / model.USDScale
	if rounded <= 0 || rounded > s.cfg.MaxUSD {
		return 0, errors.FieldError(field, errors.FieldCodeInvalid)
	}
	return rounded, nil
}

// effectiveDaily is the cap CheckDaily enforces: an override only ever raises the saved cap.
func effectiveDaily(limits model.Limits, override *float64) float64 {
	if override != nil && *override > limits.DailyUSD {
		return *override
	}
	return limits.DailyUSD
}

func limitsMetadata(limits model.Limits) map[string]any {
	return map[string]any{fieldDailyUSD: limits.DailyUSD, fieldRunUSD: limits.RunUSD}
}

// platformContext puts the platform tenant on ctx: audit.Record takes its tenant from there, and a budget change
// belongs to the platform even when the request's session carries another tenant.
func platformContext(ctx context.Context) context.Context {
	return tenant.WithID(ctx, tenant.PlatformID)
}
