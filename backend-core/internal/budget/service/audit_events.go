package service

import "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditTargetBudget        = "budget"
	auditActionLimitsUpdated = "budget.limits_updated"
	auditActionRaisedToday   = "budget.raised_today"
	// The org's own caps (M6 6.2-5): the audit row carries the org's tenant, the platform's carry tenant default.
	auditActionOrgLimitsUpdated = "budget.org_limits_updated"
	auditActionOrgRaisedToday   = "budget.org_raised_today"
	auditMetaOld                = "old"
	auditMetaNew                = "new"
	auditMetaDay                = "day"
	auditMetaEffective          = "effectiveDailyUsd"
	auditMetaOverride           = "todayOverrideUsd"
)

// Request field names (the API's JSON names) reported in VALIDATION_FAILED, and the keys of BUDGET_DAILY_EXCEEDED details.
const (
	fieldDailyUSD  = "dailyUsd"
	fieldRunUSD    = "runUsd"
	detailScope    = model.DetailScope
	detailSpentUSD = "spentUsd"
	detailLimitUSD = "limitUsd"
	detailResetsAt = "resetsAt"
)
