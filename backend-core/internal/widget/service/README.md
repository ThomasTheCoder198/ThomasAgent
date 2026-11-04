# Widget service

`VisitorService` / `VisitorServiceImpl` / `NewVisitorService(VisitorServiceParams)` implements operator `List`, `Conversations`, `Transcript`, `Erase`. Page size is injected from conversation config. Cursors encode last-seen timestamp and visitor id; malformed cursors are field errors. Erase locks ownership, signals running runs via injected `VisitorRunStopper` (the existing chat control bus with deadline + finish timeout), clears ledger visitor attribution, deletes and audits in one transaction. A failed stop prevents deletion; a failed delete or audit rolls database changes back. The audit target is the widget, and only a SHA-256 prefix identifies the erased visitor.

## Purpose
Business rules and transactions of the operator widget registry.

## Entry points
- `WidgetService` / `WidgetServiceImpl` / `NewWidgetService(WidgetServiceParams)` (`widget_service.go`): `Get`, `Put`, `RotateKey`, `Delete`.
- Consumer-declared ports: `AgentReader`, `TxRunner`, `AuditWriter`. Audit names in `audit_events.go`.

## Dependencies
- Uses: `widget/repository`, `widget/model`, `agent/model`, `platform/audit`, `platform/config`, `platform/postgres`, `platform/tenant`
- Used by: `widget/controller`, `cmd/core`

## Run & test
```bash
cd backend-core
go test ./internal/widget/service -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestWidgetAPI -count=1 -p 1
```

## Conventions
The Agent check runs before the transaction; the widget row is locked `FOR UPDATE` in PUT, rotate and delete. The platform tenant and a missing tenant are refused. Audit metadata holds the agent id and changed field names only.
