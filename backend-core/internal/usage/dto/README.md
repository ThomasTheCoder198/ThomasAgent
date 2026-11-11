# internal/usage/dto

## Purpose

LLM usage recording, pricing and reporting; JSON request/response shapes and domain conversions.

## Entry points

- `usage.go`: `NewUsageSummary`, `NewDays`, `NewModels`, `NewRoles`, `NewTools`, `UsageSummary`.

## Dependencies

- Uses: `internal/usage/model`
- Used by: `internal/usage/controller`.

## Run & test

```bash
cd backend-core
go vet ./internal/usage/dto
go test ./internal/usage/dto -count=1
```

## Conventions

Map domain totals to contract JSON; keep unknown-cost counts separate from priced sums and preserve each breakdown shape.
