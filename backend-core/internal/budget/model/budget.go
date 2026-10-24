package model

import "time"

// Limits are the two cost caps the operator edits: per UTC day (platform-wide) and per run.
type Limits struct{ DailyUSD, RunUSD float64 }

// Status is Limits plus today's override and spend. EffectiveDailyUSD is the cap CheckDaily enforces.
type Status struct {
	Limits
	TodayOverrideUSD   *float64
	EffectiveDailyUSD  float64
	SpentTodayUSD      float64
	UnpricedCallsToday int64
	ResetsAt           time.Time // next 00:00 UTC
}

// USDScale is the scale of the budget columns (numeric(14,6)); amounts are rounded to it before validation and storage.
const USDScale = 1_000_000
