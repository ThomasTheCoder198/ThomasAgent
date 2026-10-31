# Budget service

## Purpose
Rules of the cost caps: seed from `CORE_BUDGET_*` until saved, UTC day and reset, effective cap, validation, the daily
check and the audited writes.

## Entry points
- `BudgetService` / `NewBudgetService` (`budget_service.go`): `Status`, `UpdateLimits`, `RaiseToday`, `CheckDaily`, `RunCapUSD`, and (6.2-5)
  `OrgStatus`, `UpdateOrgLimits`, `RaiseOrgToday`; `CheckDaily` and `RunCapUSD` apply the platform caps and then the org's.
- `SpendReader`: what the service needs from the ledger (`usage` `UsageRepo.SumCostAcrossTenants`, and `SumCostForTenant` for an org).
- `audit_events.go`: audit actions `budget.limits_updated`, `budget.raised_today`, `budget.org_limits_updated`, `budget.org_raised_today` and the request field and error detail names.

## Dependencies
- Uses: `budget/repository`, `budget/model`, `platform/audit`, `platform/postgres`, `platform/config`, `platform/tenant`
- Used by: `budget/controller`; the chat pre-run check and run cap in 4.1-4

## Run & test
```bash
cd backend-core
go test ./internal/budget/service -count=1
```

## Conventions
Every write takes `BudgetRepo.LockMutations` first in its transaction, before reading old state (the UTC day included).
Org writes lock the org's tenant. Unit tests (`budget_service_test.go`, `budget_org_service_test.go`) use a fake repo, spend reader and transaction (no Docker) and an injected clock. See `../README.md` for the rules.
