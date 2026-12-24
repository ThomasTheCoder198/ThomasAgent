# internal/usage/controller

## Purpose

LLM usage recording, pricing and reporting; HTTP decoding, service calls and DTO responses.

## Entry points

- `usage_controller.go`: `NewUsageController(breakdown, limits)`, `UsageController`.

## Dependencies

- Uses: `internal/platform/httpx`, `internal/platform/pagination`, `internal/usage/dto`, `internal/usage/service`
- Used by: `cmd/core` route wiring.

## Run & test

```bash
cd backend-core
go vet ./internal/usage/controller
go test ./internal/usage/controller -count=1
```

## Conventions

Usage is a session-only platform reporting endpoint. Its optional orgId query filters operator-visible totals; it is not a RequireOrg-scoped business route.
