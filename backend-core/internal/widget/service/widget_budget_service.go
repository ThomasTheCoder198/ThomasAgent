package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const (
	// detailBudgetResetsAt is when the cap that refused the run starts over: the next 00:00 UTC.
	detailBudgetResetsAt = "resetsAt"
	budgetAlertKeyPrefix = "budget-exceeded"
)

// PlatformBudget is the part of budget/service.BudgetService a widget run needs first: the platform and the org's daily
// caps (R14). The consumer declares it (rule 2).
type PlatformBudget interface {
	CheckDaily(ctx context.Context) error
}

// WidgetSpendReader is the widget's own sum of today's ledger rows; widget/repository.WidgetRepo implements it.
type WidgetSpendReader interface {
	SpendSince(ctx context.Context, db postgres.DBTX, id uuid.UUID, since time.Time) (float64, error)
}

// VisitorSpendReader is the visitor's sum; widget/repository.VisitorRepo implements it.
type VisitorSpendReader interface {
	VisitorSpendSince(ctx context.Context, db postgres.DBTX, widgetID uuid.UUID, visitorID string, since time.Time) (float64, error)
}

// AlertGate says whether this is the first time key was seen within ttl (platform/oncegate over Redis).
type AlertGate interface {
	First(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// BudgetMetrics counts a refusal by scope (core_widget_budget_blocked_total).
type BudgetMetrics interface {
	ObserveWidgetBudgetBlocked(scope string)
}

// WidgetBudget is the spend gate of a widget run (R14).
type WidgetBudget interface {
	// Check refuses the run with WIDGET_BUDGET_EXCEEDED (details.scope) when a daily cap is reached, in this order:
	// platform, org, widget, visitor. A NULL widget cap costs no query. Any other failure passes through unchanged.
	Check(ctx context.Context, widget model.Widget, visitorID string) error
}

type WidgetBudgetParams struct {
	DB       postgres.DBTX
	Platform PlatformBudget
	Widgets  WidgetSpendReader
	Visitors VisitorSpendReader
	Gate     AlertGate
	Audit    AuditWriter
	Metrics  BudgetMetrics
	Log      *slog.Logger
	Now      func() time.Time
}

type WidgetBudgetImpl struct{ WidgetBudgetParams }

func NewWidgetBudget(p WidgetBudgetParams) WidgetBudget { return &WidgetBudgetImpl{p} }

func (s *WidgetBudgetImpl) Check(ctx context.Context, w model.Widget, visitorID string) error {
	day, next := s.today()
	if err := s.Platform.CheckDaily(ctx); err != nil {
		var app *errors.AppError
		if stderrors.As(err, &app) && app.Code == errors.CodeBudgetDailyExceeded {
			scope, _ := app.Details[budgetmodel.DetailScope].(string)
			return s.blocked(ctx, w, scope, day, next)
		}
		return err
	}
	if w.DailyUSD != nil {
		spent, err := s.Widgets.SpendSince(ctx, s.DB, w.ID, day)
		if err != nil {
			return errors.Normalize(err)
		}
		if spent >= *w.DailyUSD {
			return s.blocked(ctx, w, model.BudgetScopeWidget, day, next)
		}
	}
	if w.VisitorDailyUSD != nil {
		spent, err := s.Visitors.VisitorSpendSince(ctx, s.DB, w.ID, visitorID, day)
		if err != nil {
			return errors.Normalize(err)
		}
		if spent >= *w.VisitorDailyUSD {
			return s.blocked(ctx, w, model.BudgetScopeVisitor, day, next)
		}
	}
	return nil
}

// blocked is the one polite refusal whatever the scope; the scope goes in details for the operator's logs and tests, no
// spend figure does. Platform, org and widget caps alert the operator on the first block of the day only; a visitor's
// own cap is that visitor's business and only counts.
func (s *WidgetBudgetImpl) blocked(ctx context.Context, w model.Widget, scope string, day, next time.Time) error {
	if scope == model.BudgetScopeVisitor {
		s.Metrics.ObserveWidgetBudgetBlocked(scope)
	} else {
		s.alertOnce(ctx, w, scope, day, next)
	}
	return errors.ErrWidgetBudgetExceeded.WithDetails(map[string]any{
		budgetmodel.DetailScope: scope, detailBudgetResetsAt: next.Format(time.RFC3339),
	})
}

func (s *WidgetBudgetImpl) alertOnce(ctx context.Context, w model.Widget, scope string, day, next time.Time) {
	key := fmt.Sprintf("%s:%s:%s:%s", budgetAlertKeyPrefix, w.ID, scope, day.Format(time.DateOnly))
	first, err := s.Gate.First(ctx, key, max(next.Sub(s.Now()), time.Second))
	if err != nil {
		// Unknown whether the alert already went out: skip it rather than repeat it on every blocked request.
		s.Log.WarnContext(ctx, "widget budget alert gate unavailable", model.LogFieldWidgetID, w.ID.String(), budgetmodel.DetailScope, scope, logging.FieldError, err)
		return
	}
	if !first {
		return
	}
	s.Metrics.ObserveWidgetBudgetBlocked(scope)
	err = s.Audit.Record(ctx, s.DB, audit.Event{Actor: audit.ActorSystem, Action: auditActionBudgetExceeded,
		TargetType: auditTargetWidget, TargetID: w.ID.String(),
		Metadata: map[string]any{auditFieldScope: scope, auditFieldDay: day.Format(time.DateOnly)}})
	if err != nil {
		s.Log.WarnContext(ctx, "widget budget audit failed", model.LogFieldWidgetID, w.ID.String(), budgetmodel.DetailScope, scope, logging.FieldError, err)
	}
}

// today is the UTC day the clock is in and the instant it ends, the same day the budget service uses (D3).
func (s *WidgetBudgetImpl) today() (day, next time.Time) {
	day = utcDay(s.Now())
	return day, day.AddDate(0, 0, 1)
}
