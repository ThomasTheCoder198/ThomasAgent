# Budget repository

## Purpose
SQL only over `budget_limits` and `budget_overrides`. Business rules (seed, effective cap, validation, audit) are in the service.

## Entry points
- `BudgetRepo` (`budget_repository.go`): `LockMutations` (transaction-scoped serialization), `GetLimits` (found=false until the operator saves), `UpsertLimits`, `GetOverride`
  (the cap raised for one UTC date, or nil), `UpsertOverride`.

## Dependencies
- Uses: `budget/model`, `platform/postgres` (`DBTX`)
- Used by: `budget/service`

## Run & test
```bash
cd backend-core
go build ./internal/budget/repository
```

## Conventions
The tenant is an argument, never read from ctx: the budget belongs to the platform (`tenant.PlatformID`) while the daily
check runs in an org's request context. The override date is passed as UTC text (`2006-01-02`), so no driver zone rule
can shift the day. Exercised through `tests/integration/budget_api_test.go`.
