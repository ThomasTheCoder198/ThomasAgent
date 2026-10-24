package service

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditTargetBudget        = "budget"
	auditActionLimitsUpdated = "budget.limits_updated"
	auditActionRaisedToday   = "budget.raised_today"
	auditMetaOld             = "old"
	auditMetaNew             = "new"
	auditMetaDay             = "day"
	auditMetaEffective       = "effectiveDailyUsd"
	auditMetaOverride        = "todayOverrideUsd"
)

// Request field names (the API's JSON names) reported in VALIDATION_FAILED, and the keys of BUDGET_DAILY_EXCEEDED details.
const (
	fieldDailyUSD  = "dailyUsd"
	fieldRunUSD    = "runUsd"
	detailSpentUSD = "spentUsd"
	detailLimitUSD = "limitUsd"
	detailResetsAt = "resetsAt"
)
