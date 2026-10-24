# budget

## Purpose
The platform's LLM cost caps: a daily cap (per UTC day, summed over every tenant), a per-run cap, an override that
raises today's cap, and the status that shows spend against them. It reads spend from the ledger (`internal/usage`) and
does not write it. It does not start or stop runs: the pre-run check in `ChatService.Begin` and the run cap in the run
loop call `BudgetService` (`CheckDaily`, `RunCapUSD`) from M4.1-4.

## Entry points
- `model/budget.go`: `Limits` (daily and run caps), `Status` (limits, today's override, effective cap, spend, unpriced
  calls, `ResetsAt`) and `USDScale`.
- `repository/budget_repository.go`: `BudgetRepo`, SQL only over `budget_limits` and `budget_overrides`. The tenant is an
  argument, never read from ctx.
- `service/budget_service.go`: `BudgetService` (`Status`, `UpdateLimits`, `RaiseToday`, `CheckDaily`, `RunCapUSD`) and the
  consumer-declared `SpendReader` (satisfied by `usage` `UsageRepo.SumCostAcrossTenants`). `NewBudgetService(db, repo,
  spend, cfg, now)`; `cmd/core/container.go` wires it with `time.Now`.
- `controller/budget_controller.go`: `GET` and `PUT /api/v1/budget`, `POST /api/v1/budget/raise-today`, registered on the
  session group in `cmd/core/routes.go` (R11: no role exists yet; one operator).
- `dto/budget.go`: `LimitsRequest`, `RaiseRequest` (both fields required) and `StatusResponse` (`BudgetStatus` of
  `contracts/openapi/core.v1.yaml`).

## Dependencies
- Uses: `internal/platform/audit`, `platform/config` (`BudgetConfig`), `platform/postgres` (`TransactionDB`,
  `WithTransaction`), `platform/tenant`, `internal/errors`, and `auth/middleware` (the session user, controller only).
- Used by: `cmd/core` (routes and container); the chat pre-run check and run cap (4.1-4) and the Settings page (4.1-6).

## Run & test
```bash
cd backend-core
go test ./internal/budget/... -count=1
go test ./tests/integration -run TestBudgetAPI -p 1 -count=1
```
The unit tests use a fake repo, spend reader and transaction, so they need no Docker. The integration test starts Postgres
with testcontainers; on the Windows host set `DOCKER_HOST`, `TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE` and
`TESTCONTAINERS_RYUK_DISABLED=true` first.

## Conventions
- **Platform tenant only (R1).** Every row uses `tenant.PlatformID`, passed explicitly, so the check works in an org's
  request context. The audit rows are written with the platform tenant on ctx for the same reason.
- **UTC day (D3).** The day is the UTC date of the injected clock whatever zone it reports; spend is read for
  `[00:00 UTC, next 00:00 UTC)` and `ResetsAt` is the next 00:00 UTC. An override is keyed by that date, so yesterday's
  no longer applies.
- **Seed until saved (D4).** With no `budget_limits` row the limits are `CORE_BUDGET_DAILY_USD` and `CORE_BUDGET_RUN_USD`.
- **Effective cap.** The override only ever raises the cap: effective = max(daily cap, today's override). `CheckDaily`
  refuses at or over it (`BUDGET_DAILY_EXCEEDED`, details `spentUsd`, `limitUsd`, `resetsAt`); it is not a reservation,
  so two runs started just under the cap may both finish over it.
- **Validation.** Amounts are rounded to 6 decimals (the column scale), then must be `> 0` and `<= CORE_BUDGET_MAX_USD`,
  else `VALIDATION_FAILED` on `dailyUsd` or `runUsd`. A raise must also exceed the effective cap in force.
- **Serialized writes.** `UpdateLimits` and `RaiseToday` take a transaction-scoped advisory lock
  (`BudgetRepo.LockMutations`) before reading any old value, so two writes at once cannot both pass validation or log a
  stale `old` value. Reads (`Status`, `CheckDaily`, `RunCapUSD`) take no lock.
- **Audit.** `budget.limits_updated` and `budget.raised_today` are written in the same transaction as the write, with the
  session user id as actor and `old` and `new` values in the metadata.

## Common failures
- `BUDGET_DAILY_EXCEEDED` on every send → today's spend reached the effective cap → raise today's cap or the daily cap.
- `VALIDATION_FAILED` on a raise → `dailyUsd` is not above the cap in force; send a larger value.
- `unpricedCallsToday` grows → calls whose cost is unknown count as 0 in the sum; price the model (see `internal/usage`).
