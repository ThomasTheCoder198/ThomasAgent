# Composio DTOs

## Purpose
JSON request/response types of `/composio`: `KeyRequest`, `ToolkitsRequest`, `SettingsResponse` (never carries the key; `tools` is the stored meta-tool list in `customapp/dto.ToolResponse` shape) and `AccountResponse` (toolkit, status, createdAt only).

## Entry points
- `composio_dto.go`

## Dependencies
- Uses: `composio/model`
- Used by: `composio/controller`

## Run & test
```bash
cd backend-core
`go test ./internal/composio/... -count=1`
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
