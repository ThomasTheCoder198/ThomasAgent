# cmd/apptokengen

## Purpose

Command that renders the shared deterministic App-token vector.

## Entry points

- `main.go`.

## Dependencies

- Uses: `internal/apptoken`, `internal/genfile`.
- Used by: Root `task gen`.

## Run & test

```bash
cd contracts
go test ./internal/apptoken ./cmd/apptokengen -count=1
```

## Conventions

Generated `app-token.json` is never edited manually. Fixed signing seeds are test fixtures only.
