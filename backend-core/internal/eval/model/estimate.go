package model

import "github.com/google/uuid"

// EstimateInput is what a run is about to spend on: Items scored, Repeats of every judge call, the warm-up turns of
// the A3 items and what one chat run cost in the baseline (0 when unknown: only the judge part is estimated).
type EstimateInput struct {
	Items, Repeats, WarmupTurns int
	BaselineRunUSD              float64
}

// Estimate is the typed answer of RunnerService.Estimate. Reason says why it does not fit.
type Estimate struct {
	ChatUSD, JudgeUSD, TotalUSD, HeadroomUSD float64
	Fits                                     bool
	Reason                                   string
}

// BudgetHeadroom is the platform's remaining daily budget as the gate sees it.
type BudgetHeadroom struct {
	EffectiveDailyUSD, SpentTodayUSD float64
}

// Remaining is what may still be spent today; never negative.
func (h BudgetHeadroom) Remaining() float64 { return max(h.EffectiveDailyUSD-h.SpentTodayUSD, 0) }

// JudgeModel names the platform model that judges: the provider and ref the ledger prices by.
type JudgeModel struct {
	ProviderID uuid.UUID
	ModelRef   string
}
