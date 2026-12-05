# usage

## Purpose
The LLM cost ledger of core: one `llm_usage` row per model call, priced when it is written. It does not decide whether
a run may start or continue (that is `internal/budget`, M4.1-3), and it does not own the run loop that makes the calls.

## Entry points
- `service/usage_service.go` validates half-open UTC ranges and computes the default range; `controller/usage_controller.go` serves the session-only GET `/api/v1/usage` route; `repository/usage_repository.go` aggregates cost, tokens, latency and tool steps, optionally filtered by explicit `orgId`.
- `dto/usage.go` defines the UsageSummary wire response.
- `model/entry.go`: `Entry` (one ledgered call), `CostSource` (`provider`, `price_table`, `unknown`) and the two outcomes.
- `repository/usage_repository.go`: `UsageRepo`. `InsertEntry` is idempotent on `call_key`; `SummaryAcrossTenants` is called only by `UsageService`; `ListByRun` and `SumByRun` read the tenant in ctx.
- `service/ledger_service.go`: `LedgerService.Record` prices a call, stores it and returns the priced `Entry`.
  `NewModelPriceLookup` adapts `llmprovider`'s `LLMModelRepo.PriceFor` to the consumer-declared `PriceLookup`.
- Migration `20261021000001_llm_usage_budget.sql` also creates `budget_limits` and `budget_overrides` (used from 4.1-3)
  and adds `runs.cost_usd`.

## Dependencies
- Uses: `internal/platform/genkitx` (`Usage`), `platform/postgres`, `platform/tenant`, `platform/requestid`.
- Used by: the chat run loop and the model probe (4.1-2), `BudgetService` and `UsageService` (4.1-3, 4.1-5), and `internal/inspector` (`ListByRun`, joined to run steps by `step`).

## Run & test
```bash
cd backend-core
go test ./internal/usage/... -count=1
go test ./tests/integration -run 'TestUsageRepo|TestUsageMigration' -p 1 -count=1
```
The integration tests start Postgres with testcontainers; on the Windows host set `DOCKER_HOST`,
`TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE` and `TESTCONTAINERS_RYUK_DISABLED=true` first.

## Conventions
- **Cost source (R3).** `provider` when the response carries `usage.cost`. Otherwise `price_table`: tokens times the
  `input_price_per_mtok` / `output_price_per_mtok` of the platform model with the call's `(provider_id, model_ref)`.
  Otherwise `unknown`, stored as NULL, never 0. Sums treat NULL as 0 and count those rows separately (`unpriced`).
  Costs are rounded to the column scale (6 decimals) before the insert, so the entry `Record` returns equals the stored row.
- **Call keys (R4).** `call_key` is unique: run calls use `run:{runId}:c{n}`, probes `probe:{uuid}`. A repeat is
  `ON CONFLICT DO NOTHING` and is not an error.
- **Platform keys only (D6).** A call whose provider belongs to an org (`KeyOwnerTenantID` other than `tenant.PlatformID`)
  is neither priced nor stored: `Record` returns `recorded=false`. Today every provider is a platform provider.
  An empty `KeyOwnerTenantID` is a caller bug: `Record` returns `errors.ErrLedgerKeyOwnerMissing` (checked before the D6
  skip) and the caller logs it once, so a forgotten owner can never bypass the budget silently. Callers set it from
  `ResolvedModel.ProviderTenantID`. `LedgerCall.Outcome` is ignored: the outcome is `error` when `ErrorCode` is set,
  else `success`.
- **Tenancy (R1).** `Entry.TenantID` is the tenant in ctx (the org that ran the call). The budget is platform-wide, so
  the daily sum goes through `SumCostAcrossTenants`, which only `BudgetService` may call, and an org's own daily sum through
  `SumCostForTenant` (`WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3`; NULL-cost rows counted as unpriced), also only for `BudgetService`, with the tenant taken from ctx. `SummaryAcrossTenants` is only
  called by `UsageService`; every other read filters by `tenant.ID(ctx)`.
- **Usage API.** `CORE_USAGE_DEFAULT_RANGE_DAYS` selects the default (30 days); `CORE_USAGE_MAX_RANGE_DAYS` caps explicit
  ranges (92 days). Omit both `from` and `to` for the default; supplying only one is `VALIDATION_FAILED`. Explicit bounds
  must be RFC 3339, are normalised to UTC, and use half-open `[from, to)` semantics. Empty `orgId` means all tenants;
  unknown org IDs return an all-zero summary.
- **Time.** Ranges are half-open `[from, to)` and callers pass UTC bounds (D3).

## Common failures
- A ledger write fails → the caller logs it once and carries on; spend is never dropped silently by the run (R4).
- `cost_usd` is NULL → no provider cost and no price row for that model; set the model's prices to price it.

The ledger `role` is free text. `eval_judge` (`llmmodel.RoleEvalJudge`, M6 6.1-5) marks `core eval` judge calls: `run_id` NULL, `tenant_id` the eval org, the real priced cost. They count in the platform daily cap (`SumCostAcrossTenants`) and show on the Usage page, but a run's cost sums only the rows of its own `run_id`, so judge rows never enter cost per run. `eval/repository.JudgeSpendRepo` reads one eval run's judge spend back by the call-key prefix `eval-judge:<eval run id>:`.


## FB-1b collections
`GET /usage` is totals/range metadata. Row collections are `/usage/days`, `/usage/models`, `/usage/roles`, `/usage/tools`, each with the same range/org filter and shared cursor/limit/meta contract. `BreakdownService` pages the completed aggregate rows using stable semantic keys; the internal transactional summary reader remains unchanged. The frontend assembles these pages for existing charts.

## Widget runs (M7 7.4-1)
`LedgerCall` and `Entry` carry `WidgetID` and `VisitorID` for the calls of a widget run. The insert stores `visitor_id` through a lookup in `widget_visitors`, so a run that finishes after its visitor was erased writes NULL instead of the erased id (R13); `llm_usage` has no foreign key to the visitor, so an erase or purge never deletes a cost row.
`LedgerCall` and `Entry` also carry `MCPKeyID` for the calls of an MCP run; it is stored as is (no foreign key and no lookup), so deleting a key or purging its conversations never deletes a cost row.

The visitor lookup takes `FOR KEY SHARE`, serializing the usage insert with the erase service's visitor `FOR UPDATE` lock. An insert either commits before erase clears the visitor or stores NULL after deletion, including concurrent writes.

## Members (RBAC B6, spec §6.4)
The five `/usage*` routes carry the `OrgQuery(orgId, usage.read)` label. With no `orgId` they are the operator's all-tenant view (admin only; a member gets `FORBIDDEN`, even with `usage.read`). A member holding `usage.read` reads `?orgId=<own org>` only: an org they do not belong to is `NOT_FOUND`, and a member without `usage.read` there is `FORBIDDEN`. The label decides before the handler runs, so these handlers and the services below are unchanged. Prices stay visible to them (the owner's rule: a customer sees their org's usage). The org budget routes stay admin-only.
