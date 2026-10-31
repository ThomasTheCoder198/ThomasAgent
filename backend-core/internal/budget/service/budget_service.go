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
// today's cap, and the spend read from the ledger. Status, UpdateLimits and RaiseToday are always the platform
// tenant's, whatever tenant the calling request runs in. M6 6.2-5 adds the org's own optional caps beside them: the
// Org methods and the second half of CheckDaily and RunCapUSD act on the tenant in ctx, never on a request field.
type BudgetService interface {
	// Status returns the limits, today's override, the spend since 00:00 UTC and the next reset.
	Status(ctx context.Context) (model.Status, error)
	UpdateLimits(ctx context.Context, actor uuid.UUID, in model.Limits) (model.Status, error)
	// RaiseToday stores an override for the current UTC day; it must exceed the cap now in force.
	RaiseToday(ctx context.Context, actor uuid.UUID, dailyUSD float64) (model.Status, error)
	// CheckDaily refuses a new run once today's spend has reached the effective cap (BUDGET_DAILY_EXCEEDED). The
	// platform cap is checked first (details.scope "platform"), then the cap of the org in ctx (scope "org") when that
	// org has one. No tenant in ctx is an error: a safety check does not pass because the caller forgot who it is.
	CheckDaily(ctx context.Context) error
	// RunCapUSD is the smaller of the platform run cap and the org's run cap, over the caps that are set.
	RunCapUSD(ctx context.Context) (float64, error)
	// OrgStatus is the org's limits, today's override and its own spend; the tenant comes from ctx.
	OrgStatus(ctx context.Context) (model.OrgStatus, error)
	// UpdateOrgLimits saves the org's caps; a nil cap clears it, and a saved row replaces the config seed.
	UpdateOrgLimits(ctx context.Context, actor uuid.UUID, in model.OrgLimits) (model.OrgStatus, error)
	// RaiseOrgToday stores an override of the org's daily cap for the current UTC day; it must exceed the cap now in force.
	RaiseOrgToday(ctx context.Context, actor uuid.UUID, dailyUSD float64) (model.OrgStatus, error)
}

// SpendReader is declared here, where it is consumed.
type SpendReader interface {
	// SumCostAcrossTenants sums cost_usd (NULL as 0) and counts NULL-cost rows in [from, to).
	SumCostAcrossTenants(ctx context.Context, db postgres.DBTX, from, to time.Time) (costUSD float64, unpriced int64, err error)
	// SumCostForTenant is the same sum for one org (tenant_id = tenantID).
	SumCostForTenant(ctx context.Context, db postgres.DBTX, tenantID string, from, to time.Time) (costUSD float64, unpriced int64, err error)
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
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	status, err := s.Status(ctx)
	if err != nil {
		return err
	}
	if status.SpentTodayUSD >= status.EffectiveDailyUSD {
		return budgetExceeded(model.ScopePlatform, status.SpentTodayUSD, status.EffectiveDailyUSD, status.ResetsAt)
	}
	if tenantID == tenant.PlatformID {
		return nil // the platform's own context has no org cap: its row is the platform's
	}
	return s.checkOrgDaily(ctx, tenantID)
}

// checkOrgDaily reads the org's limits first: with no daily cap (no row, a cleared cap, a run-cap-only row) nothing
// else is queried, so an org that never set a budget pays one cheap lookup per run.
func (s *BudgetServiceImpl) checkOrgDaily(ctx context.Context, orgID string) error {
	limits, err := s.orgLimits(ctx, s.db, orgID)
	if err != nil {
		return err
	}
	if limits.DailyUSD == nil {
		return nil
	}
	day, next := s.today()
	override, err := s.repo.GetOverride(ctx, s.db, orgID, day)
	if err != nil {
		return err
	}
	effective := raisedCap(*limits.DailyUSD, override)
	spent, _, err := s.spend.SumCostForTenant(ctx, s.db, orgID, day, next)
	if err != nil {
		return err
	}
	if spent < effective {
		return nil
	}
	return budgetExceeded(model.ScopeOrg, spent, effective, next)
}

func (s *BudgetServiceImpl) RunCapUSD(ctx context.Context) (float64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	limits, err := s.limits(ctx, s.db)
	if err != nil {
		return 0, err
	}
	if tenantID == tenant.PlatformID {
		return limits.RunUSD, nil
	}
	org, err := s.orgLimits(ctx, s.db, tenantID)
	if err != nil {
		return 0, err
	}
	return smallestSet(limits.RunUSD, org.RunUSD), nil
}

func (s *BudgetServiceImpl) OrgStatus(ctx context.Context) (model.OrgStatus, error) {
	orgID, err := orgTenant(ctx)
	if err != nil {
		return model.OrgStatus{}, err
	}
	return s.orgStatus(ctx, s.db, orgID)
}

func (s *BudgetServiceImpl) UpdateOrgLimits(ctx context.Context, actor uuid.UUID, in model.OrgLimits) (model.OrgStatus, error) {
	orgID, err := orgTenant(ctx)
	if err != nil {
		return model.OrgStatus{}, err
	}
	daily, err := s.validOptionalCap(in.DailyUSD, fieldDailyUSD)
	if err != nil {
		return model.OrgStatus{}, err
	}
	run, err := s.validOptionalCap(in.RunUSD, fieldRunUSD)
	if err != nil {
		return model.OrgStatus{}, err
	}
	next := model.OrgLimits{DailyUSD: daily, RunUSD: run}
	err = postgres.WithTransaction(ctx, s.db, func(tx pgx.Tx) error {
		if err := s.repo.LockMutations(ctx, tx, orgID); err != nil {
			return err
		}
		old, err := s.orgLimits(ctx, tx, orgID)
		if err != nil {
			return err
		}
		if err := s.repo.UpsertOrgLimits(ctx, tx, orgID, next, actor); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: actor.String(), Action: auditActionOrgLimitsUpdated,
			TargetType: auditTargetBudget, TargetID: orgID,
			Metadata: map[string]any{auditMetaOld: orgLimitsMetadata(old), auditMetaNew: orgLimitsMetadata(next)}})
	})
	if err != nil {
		return model.OrgStatus{}, err
	}
	return s.orgStatus(ctx, s.db, orgID)
}

func (s *BudgetServiceImpl) RaiseOrgToday(ctx context.Context, actor uuid.UUID, dailyUSD float64) (model.OrgStatus, error) {
	orgID, err := orgTenant(ctx)
	if err != nil {
		return model.OrgStatus{}, err
	}
	raised, err := s.validCap(dailyUSD, fieldDailyUSD)
	if err != nil {
		return model.OrgStatus{}, err
	}
	err = postgres.WithTransaction(ctx, s.db, func(tx pgx.Tx) error {
		if err := s.repo.LockMutations(ctx, tx, orgID); err != nil {
			return err
		}
		day, _ := s.today()
		limits, err := s.orgLimits(ctx, tx, orgID)
		if err != nil {
			return err
		}
		if limits.DailyUSD == nil {
			return errors.FieldError(fieldDailyUSD, errors.FieldCodeInvalid) // no org daily cap, so nothing to raise
		}
		override, err := s.repo.GetOverride(ctx, tx, orgID, day)
		if err != nil {
			return err
		}
		effective := raisedCap(*limits.DailyUSD, override)
		if raised <= effective {
			return errors.FieldError(fieldDailyUSD, errors.FieldCodeInvalid)
		}
		if err := s.repo.UpsertOverride(ctx, tx, orgID, day, raised, actor); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: actor.String(), Action: auditActionOrgRaisedToday,
			TargetType: auditTargetBudget, TargetID: orgID, Metadata: map[string]any{
				auditMetaDay: day.Format(time.DateOnly),
				auditMetaOld: map[string]any{auditMetaEffective: effective, auditMetaOverride: override},
				auditMetaNew: map[string]any{auditMetaOverride: raised},
			}})
	})
	if err != nil {
		return model.OrgStatus{}, err
	}
	return s.orgStatus(ctx, s.db, orgID)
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

func (s *BudgetServiceImpl) orgStatus(ctx context.Context, db postgres.DBTX, orgID string) (model.OrgStatus, error) {
	limits, err := s.orgLimits(ctx, db, orgID)
	if err != nil {
		return model.OrgStatus{}, err
	}
	day, next := s.today()
	override, err := s.repo.GetOverride(ctx, db, orgID, day)
	if err != nil {
		return model.OrgStatus{}, err
	}
	spent, unpriced, err := s.spend.SumCostForTenant(ctx, db, orgID, day, next)
	if err != nil {
		return model.OrgStatus{}, err
	}
	status := model.OrgStatus{Limits: limits, TodayOverrideUSD: override, SpentTodayUSD: spent, UnpricedCallsToday: unpriced, ResetsAt: next}
	if limits.DailyUSD != nil {
		effective := raisedCap(*limits.DailyUSD, override)
		status.EffectiveDailyUSD = &effective
	}
	return status, nil
}

// orgLimits is the org's saved row, or the typed-config seed until the org saves one. A seed of 0 and a missing row both
// read as nil caps: "no org cap", never a zero budget.
func (s *BudgetServiceImpl) orgLimits(ctx context.Context, db postgres.DBTX, orgID string) (model.OrgLimits, error) {
	limits, found, err := s.repo.GetOrgLimits(ctx, db, orgID)
	if err != nil {
		return model.OrgLimits{}, err
	}
	if !found {
		return model.OrgLimits{DailyUSD: seedCap(s.cfg.OrgDailyUSD), RunUSD: seedCap(s.cfg.OrgRunUSD)}, nil
	}
	return limits, nil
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

// validOptionalCap is validCap for a cap that may be absent: nil stays nil (it clears the cap).
func (s *BudgetServiceImpl) validOptionalCap(value *float64, field string) (*float64, error) {
	if value == nil {
		return nil, nil
	}
	valid, err := s.validCap(*value, field)
	if err != nil {
		return nil, err
	}
	return &valid, nil
}

// effectiveDaily is the cap CheckDaily enforces: an override only ever raises the saved cap.
func effectiveDaily(limits model.Limits, override *float64) float64 {
	return raisedCap(limits.DailyUSD, override)
}

func raisedCap(capUSD float64, override *float64) float64 {
	if override != nil && *override > capUSD {
		return *override
	}
	return capUSD
}

// seedCap turns a config seed into an optional cap: 0 (or less) is "no cap".
func seedCap(seed float64) *float64 {
	if seed <= 0 {
		return nil
	}
	return &seed
}

// smallestSet is the smaller of two run caps over the ones that are set (> 0); none set returns 0, the loop's "no cap".
func smallestSet(platform float64, org *float64) float64 {
	if org == nil || *org <= 0 {
		return platform
	}
	if platform <= 0 || *org < platform {
		return *org
	}
	return platform
}

// orgTenant is the org whose budget a call acts on: the tenant of ctx. The platform tenant is refused, because its
// budget_limits row is the platform's own and must never be written or read as an org's.
func orgTenant(ctx context.Context) (string, error) {
	orgID, err := tenant.ID(ctx)
	if err != nil {
		return "", err
	}
	if orgID == tenant.PlatformID {
		return "", errors.ErrNotFound
	}
	return orgID, nil
}

func budgetExceeded(scope string, spent, limit float64, resetsAt time.Time) error {
	return errors.ErrBudgetDailyExceeded.WithDetails(map[string]any{
		detailScope:    scope,
		detailSpentUSD: spent,
		detailLimitUSD: limit,
		detailResetsAt: resetsAt.Format(time.RFC3339),
	})
}

func orgLimitsMetadata(limits model.OrgLimits) map[string]any {
	return map[string]any{fieldDailyUSD: limits.DailyUSD, fieldRunUSD: limits.RunUSD}
}

func limitsMetadata(limits model.Limits) map[string]any {
	return map[string]any{fieldDailyUSD: limits.DailyUSD, fieldRunUSD: limits.RunUSD}
}

// platformContext puts the platform tenant on ctx: audit.Record takes its tenant from there, and a budget change
// belongs to the platform even when the request's session carries another tenant.
func platformContext(ctx context.Context) context.Context {
	return tenant.WithID(ctx, tenant.PlatformID)
}
