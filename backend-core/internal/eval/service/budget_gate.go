package service

import (
	"context"

	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

// BudgetReader is the part of budgetservice.BudgetService the gate reads; the budget is always the platform's.
type BudgetReader interface {
	Status(ctx context.Context) (budgetmodel.Status, error)
	CheckDaily(ctx context.Context) error
}

// budgetGate adapts the budget service to BudgetGate: it only reads, so the runner cannot change a limit.
type budgetGate struct{ budget BudgetReader }

func NewBudgetGate(budget BudgetReader) BudgetGate { return budgetGate{budget: budget} }

func (g budgetGate) CheckDaily(ctx context.Context) error { return g.budget.CheckDaily(ctx) }

func (g budgetGate) Status(ctx context.Context) (model.BudgetHeadroom, error) {
	status, err := g.budget.Status(ctx)
	if err != nil {
		return model.BudgetHeadroom{}, err
	}
	return model.BudgetHeadroom{EffectiveDailyUSD: status.EffectiveDailyUSD, SpentTodayUSD: status.SpentTodayUSD}, nil
}
