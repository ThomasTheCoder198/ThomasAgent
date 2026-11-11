# internal/inspector/model

## Purpose

Run inspection and the join between recorded steps, usage and trace links; domain types and rules without I/O.

## Entry points

- `inspection.go`: `Inspection`, `InspectedStep`.

## Dependencies

- Uses: `internal/conversation/model`, `internal/usage/model`
- Used by: `internal/inspector/service` and DTO conversion in `internal/inspector/dto`; storage comes through service ports, not an inspector repository.

## Run & test

```bash
cd backend-core
go vet ./internal/inspector/model
go test ./internal/inspector/model -count=1
```

## Conventions

Inspection joins run steps to ledger costs; nil CostUSD means unknown, not zero. These types do not read storage or establish tenant scope.
