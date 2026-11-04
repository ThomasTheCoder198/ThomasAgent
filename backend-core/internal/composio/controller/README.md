# Composio controller

## Purpose
HTTP handlers of `/api/v1/orgs/{orgId}/composio`: read the request, call the service, write a DTO. The per-org key route is removed; `GET .../accounts` keeps `COMPOSIO_UNAVAILABLE` and `COMPOSIO_REJECTED` in the body (`FailExposing`).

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

## Paging
`HandleListAccounts` takes `cursor` + `limit` and passes them to Composio (its `next_cursor` comes back as `meta.page.cursor`); a cursor longer than 512 characters is `VALIDATION_FAILED`.
