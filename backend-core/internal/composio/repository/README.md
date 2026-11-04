# Composio repository

## Purpose
SQL for `composio_connections` and the delete of the org's `kind='composio'` `tool_sources` row (its cascade removes the connection, tools and Agent enablements). Every method scopes by the tenant in ctx; a missing row is `COMPOSIO_NOT_CONFIGURED`.

## Entry points
- `connection_repository.go`

## Dependencies
- Uses: `composio/model`, `platform/postgres`, `platform/tenant`
- Used by: `composio/service`

## Run & test
```bash
cd backend-core
`go test ./tests/integration -run TestComposioAPI -count=1 -p 1` (see the module README for the Docker variables)
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.

## Platform Composio credential

The platform key replaces per-org vault credentials (FB-4b). Configuration and migration behavior: [Composio service](../service/README.md#platform-composio-credential-2026-11-05).
