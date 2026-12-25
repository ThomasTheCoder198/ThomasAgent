package model

import (
	stderrors "errors"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// DetailScope is the details key of BUDGET_DAILY_EXCEEDED that names whose cap refused the run (ScopePlatform or
// ScopeOrg). It is the only detail a caller without usage.read may see.
const DetailScope = "scope"

// DetailResetsAt is the refusal detail that says when a daily cap starts over.
const DetailResetsAt = "resetsAt"

// ScopeOnly strips a budget refusal down to its code and details.scope, for a caller that may not see money (RBAC D12:
// no spentUsd, limitUsd or resetsAt). Any other error comes back unchanged.
func ScopeOnly(err error) error {
	var appErr *errors.AppError
	if !stderrors.As(err, &appErr) || appErr.Code != errors.CodeBudgetDailyExceeded {
		return err
	}
	details := map[string]any{}
	if scope, ok := appErr.Details[DetailScope]; ok {
		details[DetailScope] = scope
	}
	return errors.ErrBudgetDailyExceeded.WithDetails(details)
}
