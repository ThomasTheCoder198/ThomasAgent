# Budget controller

## Purpose
HTTP handlers only: read the request, call `BudgetService`, write a DTO. It never touches the repository.

## Entry points
- `BudgetController` (`budget_controller.go`): `HandleGetBudget`, `HandleUpdateLimits`, `HandleRaiseToday`. The two writes take
  the actor from the session user (`authmiddleware.UserFromContext`) and answer `UNAUTHENTICATED` without one.

## Dependencies
- Uses: `budget/service`, `budget/dto`, `auth/middleware`, `platform/httpx`
- Used by: `cmd/core` (session group of `routes.go`)

## Run & test
```bash
cd backend-core
go build ./internal/budget/controller
```

## Conventions
Covered over HTTP, behind the real session and CSRF middleware, by `tests/integration/budget_api_test.go`.
