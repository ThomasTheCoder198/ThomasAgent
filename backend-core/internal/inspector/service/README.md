# internal/inspector/service

## Purpose

Run inspection and the join between recorded steps, usage and trace links; business rules over injected dependencies.

## Entry points

- `inspector_service.go`: `NewInspectorService`, `RunSource`, `ConversationSource`, `LedgerSource`, `InspectorService`, `InspectorServiceImpl`.

## Dependencies

- Uses: `internal/conversation/model`, `internal/errors`, `internal/inspector/model`, `internal/platform/outbound`, `internal/platform/postgres`, `internal/usage/model`
- Used by: `internal/inspector/controller` and runtime wiring in `cmd/core`.

## Run & test

```bash
cd backend-core
go vet ./internal/inspector/service
go test ./internal/inspector/service -count=1
```

## Conventions

Read the tenant-scoped run and prove the session user owns its conversation before joining steps and ledger rows. Phoenix links are absent when no base URL or trace id exists.
