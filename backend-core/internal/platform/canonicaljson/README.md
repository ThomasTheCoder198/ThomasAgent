# Canonical JSON

## Purpose

One canonical JSON SHA-256 algorithm for tool input audit/approval checks and MCP definition drift.

## Entry points

- `SHA256(value any) (string, error)`: marshal, decode with `UseNumber`, re-marshal with sorted keys and original numbers, then hex SHA-256.

## Dependencies

- Uses: Go standard library.
- Used by: `chat/service.InputSHA256` and `platform/mcpx.Fingerprint`.

## Run & test

```bash
cd backend-core
go test ./internal/platform/canonicaljson -count=1
```

## Conventions

Return raw errors; consumers map them to their catalog errors. Preserve JSON number values through canonicalization.
