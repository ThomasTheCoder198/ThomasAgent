# Composio client

## Purpose
Composio's REST API (`RESTClient`): `CreateSession` and `ListConnectedAccounts` with the platform key and org-scoped user ID (taken per call, never stored). `GuardConfig` is the SSRF policy of the HTTP client wired in `cmd/core`. Origin check of the returned MCP URL, no redirects, status mapping to `COMPOSIO_REJECTED`/`COMPOSIO_UNAVAILABLE`, one `composio call` log line per call without secrets. No database access, no business rule.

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

`ListConnectedAccounts(params)` reads ONE Composio page: our `limit` is Composio's page size and Composio's `next_cursor` is our `meta.page.cursor`, passed through untouched (FB-1; it used to walk up to 10 pages). Only toolkit, status and creation time are kept.

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
