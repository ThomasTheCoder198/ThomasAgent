# Composio controller

## Purpose
HTTP handlers of `/api/v1/orgs/{orgId}/composio`: read the request, call the service, write a DTO. `PUT .../key` answers 204 without a body; `GET .../accounts` keeps `COMPOSIO_UNAVAILABLE` and `COMPOSIO_REJECTED` in the body (`FailExposing`).

## Entry points
- `composio_controller.go`

## Dependencies
- Uses: `composio/service`, `composio/dto`, `platform/httpx`
- Used by: `cmd/core`

## Run & test
```bash
cd backend-core
`go test ./tests/integration -run TestComposioAPI -count=1 -p 1` (see the module README for the Docker variables)
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
- `HandlePutKey` answers a value with a control byte as 400 `VALIDATION_FAILED` (`fields: [{field: "value", code: "INVALID"}]`) before any outbound call; the value is never echoed (`composio_controller_test.go`).
