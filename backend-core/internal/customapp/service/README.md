# Custom App service

## Purpose
The App registry's business rules: parse and store immutable versions, activate them, keep the operator's tool rows safe across versions, and audit every change. It opens each transaction itself and calls repositories only inside it.

## Entry points
- `AppService` / `NewAppService` (`app_service.go`): `List`, `Get`, `Upload`, `Activate`, `Delete`.
- `AppRepository`, `ToolRepository`, `TxRunner`, `AuditWriter`: the ports the service declares (rule 2). In `cmd/core` they are `customapp/repository`, `postgres.NewTransactor(pool)` and `audit.NewWriter()`.
- `audit_events.go`: the audit action, target and metadata names.

## Dependencies
- Uses: `customapp/manifest` (`Parse`), `customapp/model`, `platform/config` (`CustomAppConfig`), `platform/audit`, `auth/middleware` (`UserFromContext`, for the actor)
- Used by: `customapp/controller`

## Run & test
```bash
cd backend-core
go test ./internal/customapp/service -count=1
```
The tests use in-memory fakes (`harness_test.go`) and need no database; the SQL path is covered by `tests/integration/custom_app_*_test.go`.

## Conventions
- `Upload` order: parse (limits from config, `RequireService: true`), then one transaction: find or create the app and its source, find or insert the version, audit `app.version.uploaded`, activate when first or asked.
- `activate` is the one activation path (upload and rollback): it re-reads the version, sets it active, applies R16 to every tool, then audits `app.version.activated`.
- Reads (`List`, `Get`) also run in a transaction so the app, versions and tools of one answer are consistent.
- The audit actor is `user:<id>` from ctx, or `system` when there is none.
