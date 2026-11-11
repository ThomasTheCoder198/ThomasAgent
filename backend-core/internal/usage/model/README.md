# internal/usage/model

## Purpose

LLM usage recording, pricing and reporting; domain types and rules without I/O.

## Entry points

- `entry.go`: `CostSource`, `Entry`.
- `summary.go`: `Summary`, `DayRow`, `ModelRow`, `RoleRow`, `ToolRow`.

## Dependencies

- Uses: standard-library time and google/uuid; no platform helpers or I/O.
- Used by: The `usage` controller, service and persistence layers.

## Run & test

```bash
cd backend-core
go vet ./internal/usage/model
go test ./internal/usage/model -count=1
```

## Conventions

Entry.CostUSD is nil for unknown cost, never zero by default. Summary uses a half-open UTC interval; model types do not fetch data or establish tenant scope.
