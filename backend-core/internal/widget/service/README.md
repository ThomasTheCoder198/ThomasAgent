# Widget service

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
