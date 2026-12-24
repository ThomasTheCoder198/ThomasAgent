# internal/jobs/model

## Purpose

Org-scoped dead-letter listing, replay, discard and ingest-summary access; domain types and rules without I/O.

## Entry points

- `dead_letter.go`: `Origin`, `Source`, `SourceStatus`, `IDs`, `DeadLetter`, `SourceList`.

## Dependencies

- Uses: `internal/conversation/model`, `internal/platform/ragx`
- Used by: `internal/jobs/service`, request/response mapping in `internal/jobs/dto` and controller pagination.

## Run & test

```bash
cd backend-core
go vet ./internal/jobs/model
go test ./internal/jobs/model -count=1
```

## Conventions

Source names are origin:stream. Core chat.runs is not replayable; ragx ingest and KB purge sources are. Keep unavailable sources distinct from empty queues.
