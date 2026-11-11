# internal/inspector/dto

## Purpose

Run inspection and the join between recorded steps, usage and trace links; JSON request/response shapes and domain conversions.

## Entry points

- `inspection.go`: `NewRunInspection`, `RunInspection`, `InspectedRun`, `InspectedStep`.

## Dependencies

- Uses: `internal/conversation/model`, `internal/inspector/model`
- Used by: `internal/inspector/controller`.

## Run & test

```bash
cd backend-core
go vet ./internal/inspector/dto
go test ./internal/inspector/dto -count=1
```

## Conventions

Keep absent step detail as an empty JSON object, not null. Preserve resumed-from/resumed-by ids so the UI can follow an approval continuation.
