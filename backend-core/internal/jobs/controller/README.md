# internal/jobs/controller

## Purpose

Org-scoped dead-letter listing, replay, discard and ingest-summary access; HTTP decoding, service calls and DTO responses.

## Entry points

- `jobs_controller.go`: `NewJobsController`, `JobsController`.

## Dependencies

- Uses: `internal/auth/middleware`, `internal/errors`, `internal/jobs/dto`, `internal/jobs/model`, `internal/jobs/service`, `internal/platform/httpx`, `internal/platform/pagination`
- Used by: `cmd/core` route wiring.

## Run & test

```bash
cd backend-core
go vet ./internal/jobs/controller
go test ./internal/jobs/controller -count=1
```

## Conventions

RequireOrg supplies the tenant; replay/discard also require the session actor. Source names contain a colon and cursors page one source at a time.
