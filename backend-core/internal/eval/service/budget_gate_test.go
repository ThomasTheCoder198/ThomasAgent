package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

type fakeBudget struct {
	status budgetmodel.Status
	err    error
	checks int
}

func (f *fakeBudget) Status(context.Context) (budgetmodel.Status, error) { return f.status, nil }
func (f *fakeBudget) CheckDaily(context.Context) error {
	f.checks++
	return f.err
}

func TestBudgetGate_StatusIsTheEffectiveCapAndTodaysSpend(t *testing.T) {
	budget := &fakeBudget{status: budgetmodel.Status{EffectiveDailyUSD: 7.5, SpentTodayUSD: 2.25}}
	headroom, err := NewBudgetGate(budget).Status(ctx)
	require.NoError(t, err)
	require.Equal(t, model.BudgetHeadroom{EffectiveDailyUSD: 7.5, SpentTodayUSD: 2.25}, headroom)
	require.InDelta(t, 5.25, headroom.Remaining(), 1e-9)
}

func TestBudgetGate_CheckDailyPassesTheBudgetServicesRefusalThrough(t *testing.T) {
	budget := &fakeBudget{err: errors.ErrBudgetDailyExceeded}
	require.ErrorIs(t, NewBudgetGate(budget).CheckDaily(ctx), errors.ErrBudgetDailyExceeded)
	require.Equal(t, 1, budget.checks)
}

func TestBudgetHeadroom_RemainingNeverGoesNegative(t *testing.T) {
	require.Zero(t, model.BudgetHeadroom{EffectiveDailyUSD: 1, SpentTodayUSD: 3}.Remaining())
}
