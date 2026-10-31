# Budget repository

## Purpose
SQL only over `budget_limits` and `budget_overrides`. Business rules (seed, effective cap, validation, audit) are in the service.

## Entry points
- `BudgetRepo` (`budget_repository.go`): `LockMutations` (transaction-scoped serialization), `GetLimits` (found=false until the operator saves), `UpsertLimits`, `GetOverride`
  (the cap raised for one UTC date, or nil), `UpsertOverride`, and for the org budget (6.2-5) `GetOrgLimits` / `UpsertOrgLimits`
  (a NULL cap is "no cap"; a saved row without caps stays distinct from no row, so the config seed stops applying).
  `budget_limits.daily_usd` / `run_usd` are nullable since migration `20261031000001`.

## Dependencies
- Uses: `budget/model`, `platform/postgres` (`DBTX`)
- Used by: `budget/service`

## Run & test
```bash
cd backend-core
go build ./internal/budget/repository
```

## Conventions
The tenant is an argument, never read from ctx: the platform budget belongs to `tenant.PlatformID` while the daily
check runs in an org's request context, and an org's rows are keyed by the org's tenant id (the service passes the ctx tenant). The override date is passed as UTC text (`2006-01-02`), so no driver zone rule
can shift the day. Exercised through `tests/integration/budget_api_test.go`.
