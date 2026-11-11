# internal/jobs/service

## Purpose

Org-scoped dead-letter listing, replay, discard and ingest-summary access; business rules over injected dependencies.

## Entry points

- `audit_events.go`.
- `dead_letter_service.go`: `NewDeadLetterService`, `CoreDeadLetters`, `RagxJobs`, `DeadLetterService`, `DeadLetterServiceImpl`.

## Dependencies

- Uses: `internal/conversation/model`, `internal/errors`, `internal/jobs/model`, `internal/platform/audit`, `internal/platform/jobs`, `internal/platform/pagination`, `internal/platform/postgres`
- Used by: `internal/jobs/controller` and runtime wiring in `cmd/core`.

## Run & test

```bash
cd backend-core
go vet ./internal/jobs/service
go test ./internal/jobs/service -count=1
```

## Conventions

Scope core entries by context tenant and ragx calls by the signed oid claim. A ragx outage marks only its sources unavailable; core chat runs cannot be replayed.
