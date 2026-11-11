# internal/jobs/dto

## Purpose

Org-scoped dead-letter listing, replay, discard and ingest-summary access; JSON request/response shapes and domain conversions.

## Entry points

- `dead_letter.go`: `NewDeadLetterSourceLists`, `NewIngestSummaryResponse`, `DeadLetterIds`, `DeadLetter`, `DeadLetterSourceList`, `ReplayRequest`.

## Dependencies

- Uses: `internal/errors`, `internal/jobs/model`
- Used by: `internal/jobs/controller`.

## Run & test

```bash
cd backend-core
go vet ./internal/jobs/dto
go test ./internal/jobs/dto -count=1
```

## Conventions

Replay entryIds must be present: null means all entries, while a list selects explicit ids. Responses expose ids and catalog codes, never failed-job payloads.
