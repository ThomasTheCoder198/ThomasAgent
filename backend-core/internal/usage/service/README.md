# internal/usage/service

## Purpose

LLM usage recording, pricing and reporting; business rules over injected dependencies.

## Entry points

- `breakdown_service.go`: `NewBreakdownService`, `BreakdownService`, `BreakdownServiceImpl`.
- `ledger_service.go`: `NewLedgerService`, `NewModelPriceLookup`, `LedgerService`, `LedgerCall`, `PriceLookup`, `LedgerServiceImpl`.
- `summary_page.go`.
- `usage_service.go`: `NewUsageService`, `UsageReader`, `UsageService`, `UsageServiceImpl`.

## Dependencies

- Uses: `internal/errors`, `internal/platform/config`, `internal/platform/genkitx`, `internal/platform/pagination`, `internal/platform/postgres`, `internal/platform/requestid`, `internal/platform/tenant`
- Used by: `internal/usage/controller` and runtime wiring in `cmd/core`.

## Run & test

```bash
cd backend-core
go vet ./internal/usage/service
go test ./internal/usage/service -count=1
```

## Conventions

Ledger writes take tenant from context and record platform-key calls only; nil cost stays unknown. Operator summary deliberately aggregates across tenants, with an optional org filter, inside a read-only repeatable-read transaction.
