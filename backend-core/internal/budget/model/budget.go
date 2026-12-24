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

// The API's JSON names of the caps: field errors and audit metadata use them.
const (
	FieldDailyUSD = "dailyUsd"
	FieldRunUSD   = "runUsd"
)

// OrgLimits are one org's optional caps. A nil cap means "no org cap": an org without a row, a cleared cap and a 0
// seed all read the same, never as a zero budget (M6 6.2-5).
type OrgLimits struct{ DailyUSD, RunUSD *float64 }

// OrgStatus is OrgLimits plus today's override and the org's own spend. EffectiveDailyUSD is nil while the org has no
// daily cap, because then only the platform cap applies.
type OrgStatus struct {
	Limits             OrgLimits
	TodayOverrideUSD   *float64
	EffectiveDailyUSD  *float64
	SpentTodayUSD      float64
	UnpricedCallsToday int64
	ResetsAt           time.Time // next 00:00 UTC
}

// Scope names whose cap refused a run (BUDGET_DAILY_EXCEEDED details.scope).
const (
	ScopePlatform = "platform"
	ScopeOrg      = "org"
)
