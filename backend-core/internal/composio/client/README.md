# Composio client

## Purpose
Composio's REST API (`RESTClient`): `CreateSession` and `ListConnectedAccounts` with the org's key (taken per call, never stored). `GuardConfig` is the SSRF policy of the HTTP client wired in `cmd/core`. Origin check of the returned MCP URL, no redirects, status mapping to `COMPOSIO_REJECTED`/`COMPOSIO_UNAVAILABLE`, one `composio call` log line per call without secrets. No database access, no business rule.

## Entry points
- `rest_client.go`, `tool_lister.go` (`ToolLister`: connect to an MCP endpoint through the shared `mcpx.Dialer`, list every page, close; the endpoint carries the key)

## Dependencies
- Uses: `platform/outbound`, `platform/config`, `platform/logging`, `composio/model`
- Used by: `composio/service`, `cmd/core`

## Run & test
```bash
cd backend-core
`go test ./internal/composio/client -count=1`
```

`ListConnectedAccounts` follows `next_cursor` for up to 10 pages (3b.5-4); only toolkit, status and creation time are kept.

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
