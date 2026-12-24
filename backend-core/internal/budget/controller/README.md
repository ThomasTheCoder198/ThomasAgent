# Budget controller

## Purpose
HTTP handlers only: read the request, call `BudgetService`, write a DTO. It never touches the repository.

## Entry points
- `BudgetController` (`budget_controller.go`): `HandleGetBudget`, `HandleUpdateLimits`, `HandleRaiseToday`, and (6.2-5, behind
  `RequireOrg`) `HandleGetOrgBudget`, `HandleUpdateOrgLimits`, `HandleRaiseOrgToday`. The writes take the actor from the
  session user (`authmiddleware.UserIDFromContext`) and answer `UNAUTHENTICATED` without one. The org handlers pass no org
  id on: the service reads the tenant `RequireOrg` put on ctx.

## Dependencies
- Uses: `budget/service`, `budget/dto`, `auth/middleware`, `platform/httpx`
- Used by: `cmd/core` (session group of `routes.go`)

## Run & test
```bash
cd backend-core
go build ./internal/budget/controller
```

## Conventions
Covered over HTTP, behind the real session and CSRF middleware, by `tests/integration/budget_api_test.go`; the org routes behind the
real `RequireOrg` by `tests/integration/budget_org_test.go`.
