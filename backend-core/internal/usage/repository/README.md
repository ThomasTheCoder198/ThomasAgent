# internal/usage/repository

## Purpose

LLM usage recording, pricing and reporting; SQL over the caller-supplied database or transaction.

## Entry points

- `usage_repository.go`: `NewUsageRepo`, `UsageRepo`.

## Dependencies

- Uses: `internal/conversation/model`, `internal/platform/postgres`, `internal/platform/tenant`, `internal/usage/model`
- Used by: `internal/usage/service` and other consumer-declared ports.

## Run & test

```bash
cd backend-core
go vet ./internal/usage/repository
go test ./internal/usage/repository -count=1
```

## Conventions

Tenant-scoped run reads coexist with explicitly named across-tenant operator/budget aggregates. Insert is idempotent by call_key and nulls visitor attribution when an erased visitor no longer exists.
