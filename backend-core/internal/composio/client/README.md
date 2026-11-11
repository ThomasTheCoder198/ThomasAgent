# Composio client

## Purpose
Composio REST clients use the platform key and org-scoped user id passed per call, never stored. `RESTClient` owns session creation and one-page account reads; `CatalogClient` owns catalog pages, toolkit lookup, all account pages, authorization links and account deletion. `GuardConfig` is the outbound SSRF policy wired in `cmd/core`. Redirects are not followed; account ids remain internal. The clients record bounded operation names and status/duration without logging keys, user ids, session ids, account ids or link URLs.

## Entry points
- `rest_client.go`, `catalog_client.go`, `tool_lister.go` (`ToolLister`: connect to an MCP endpoint through the shared `mcpx.Dialer`, list every page, close; the endpoint carries the key)

## Dependencies
- Uses: `platform/outbound`, `platform/config`, `platform/logging`, `composio/model`
- Used by: `composio/service`, `cmd/core`

## Run & test
```bash
cd backend-core
`go test ./internal/composio/client -count=1`
```

`ListConnectedAccounts(params)` reads ONE Composio page: our `limit` is Composio's page size and Composio's `next_cursor` is our `meta.page.cursor`, passed through untouched. The catalog service uses the all-pages account reader only when it must build the complete Connected scope or disconnect every account for one toolkit. Public DTOs retain toolkit, status, label and creation time, never the account id.

The catalog page is global for the platform key. Only idempotent GETs retry retryable 429/5xx errors with the shared retry policy; link creation and account deletion are never retried here.

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.
