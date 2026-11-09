package model

// Budget scopes name whose daily cap refused a widget run (WIDGET_BUDGET_EXCEEDED details.scope, R14). Platform and org
// are the budget service's own scopes, passed through.
const (
	BudgetScopePlatform = "platform"
	BudgetScopeOrg      = "org"
	BudgetScopeWidget   = "widget"
	BudgetScopeVisitor  = "visitor"
)
