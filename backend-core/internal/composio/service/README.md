# Composio service

## Purpose
Business rules of the org's Composio connection: platform credential injection, toolkits, delete with cascade, session creation and reuse (`EnsureSession`), live accounts, the meta-tool sync (`Refresh`, via `customapp/toolsync`) and the run's MCP endpoint (`OpenEndpoint`, `RenewEndpoint`, `RecordFailure`). Transactions start and end here; REST calls run outside any transaction. Consumer-declared ports: `ConnectionRepository`, `ToolSourceRepository`, `SessionClient`, `TxRunner`, `AuditWriter`, and for `Refresh` (option `WithSync`) `ToolStore` and `ToolLister`.

## Entry points
- `composio_service.go`, `composio_sync.go`

## Dependencies
- Uses: `composio/client`, `composio/model`, `customapp/toolsync`, `platform/mcpx` (endpoint, fingerprint), `platform/audit`
- Used by: `composio/controller`, `cmd/core`

## Connect link (R13, 3b.5-4)
`connect_rewrite.go`: `rewriteConnectResult(result, now, ttl, allowedHosts)` is a pure function applied (through `ComposioServiceImpl.RewriteConnect`, set up with `WithConnectLinks(CORE_COMPOSIO_CONNECT_HOSTS, CORE_COMPOSIO_CONNECT_LINK_TTL)`) to the result of `COMPOSIO_MANAGE_CONNECTIONS`. Composio answers as MCP text content that holds JSON (no structuredContent): a string that parses as a JSON object or array is walked like the rest, any other string contributes each URL in it. Every such URL is a link; each must be `https` on an allowed host (no user info), else the whole result becomes `MCP_TOOL_FAILED` with `details.reason=connect_host` (plus `host` and `field`, never the path or query; the run caller logs `composio connect link refused` with them) and no part of the original (a tool failure, not a dead source, so the key is not marked rejected). Accepted links move to the UI output as `{ui:{type:connect,toolkit,url,expiresAt}}` (`expiresAt` = now + TTL; several toolkits add `connections: [...]`), and the model text becomes "A connection link was shown to the user for <toolkits>; continue after they connect. Never write a connection link in your answer; tell the user to use the connect button shown with this result." (the last sentence stops a model from inventing a generic link). The URL is a temporary auth capability: never in model text, logs, audit rows or errors. Without `WithConnectLinks` every link is refused. The run caller (`mcp/client`) applies it; `GET /composio/accounts` lists the connected accounts live (one cursor page, `{toolkit,status,createdAt}`).

## Run & test
```bash
cd backend-core
`go test ./internal/composio/service -count=1`
```

## Conventions
- The key, the session id and the MCP URL never reach a log line, an error message or an audit row. Rules and the REST contract are in `../README.md`.

## Platform Composio credential (2026-11-05)

Set the secret `CORE_COMPOSIO_API_KEY` in the process environment or deployment `.env`; never put it in `config.yaml`. Compose loads it through `env_file`. Rename a legacy `COMPOSIO_API_KEY` variable to `CORE_COMPOSIO_API_KEY`; no alias is added. Restart core and its worker after rotation. The API and UI never accept or return this key. `configured` (and the compatibility `hasKey` flag) reports platform key presence; missing configuration returns `COMPOSIO_NOT_CONFIGURED` for toolkit/session/account operations.

Connected accounts and sessions remain org-scoped with `user_id = thomas-org-<tenant_id>` from trusted context. Saving toolkits creates the org connection. Deleting it leaves the platform credential intact. Migration `20261105000001_composio_platform_key.sql` discards old Composio sources/connections and their vault secrets; down restores only the old schema, never discarded credentials. Re-select org toolkits after migrating.
