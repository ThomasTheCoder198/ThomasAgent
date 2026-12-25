# Custom App service

## Purpose
The App registry's business rules: parse and store immutable versions, activate them, keep the operator's tool rows safe across versions, and audit every change. It opens each transaction itself and calls repositories only inside it.

Source changes lock the Agent and then selected apps in id order before checking liveness and the cap. The locks last through replacement and audit so competing PUTs store a whole requested set and a concurrent deletion cannot re-enable its source.

## Entry points
- `AppService` / `NewAppService` (`app_service.go`): `List`, `Get`, `Upload`, `Activate`, `Delete`; and in `tool_settings.go` `UpdateTool`, `SetAgentSources`, `AgentSources`, `OfferedTools`, `OfferedExternalTools` (MCP and Composio tools with their model names set, R3: MCP `mcp_<slug>_<tool>`, a Composio meta tool verbatim; a stored Composio name the provider would refuse is not offered), `ListToolCalls`.
- `AppRepository`, `ToolRepository`, `AgentSourceRepository`, `ToolCallRepository`, `AgentReader`, `TxRunner`, `AuditWriter`: the ports the service declares (rule 2). In `cmd/core` they are `customapp/repository`, `cmd/core`'s `agentLookup` over the agent repository (existence check, tenant-scoped), `postgres.NewTransactor(pool)` and `audit.NewWriter()`. `NewAppService` also takes `kbToolCount` and `maxTools` for the per-Agent cap.
- `audit_events.go`: the audit action, target and metadata names.

## Dependencies
- Uses: `customapp/manifest` (`Parse`), `customapp/model`, `platform/config` (`CustomAppConfig`), `platform/audit`, `auth/middleware` (`AuditActorFromContext`, for the actor)
- Used by: `customapp/controller`

## Run & test
```bash
cd backend-core
go test ./internal/customapp/service -count=1
```
The tests use in-memory fakes (`harness_test.go`) and need no database; the SQL path is covered by `tests/integration/custom_app_*_test.go`.

## Conventions
- `Upload` order: parse (limits from config, `RequireService: true`), then one transaction: find or create the app and its source, find or insert the version, audit `app.version.uploaded`, activate when first or asked.
- `activate` is the one activation path (upload and rollback): it re-reads the version, sets it active, applies R16 to every tool, then audits `app.version.activated`.
- Reads (`List`, `Get`) also run in a transaction so the app, versions and tools of one answer are consistent.
- The audit actor is `user:<id>` from ctx, or `system` when there is none.
- `UpdateTool` validates the request, locks the tool's app row, re-reads the tool under the lock, and refuses `public: true` unless the active manifest declares the tool public. It returns a `ToolView` (the tool with its definition and model name). Unchanged values write and audit nothing.
- `NewAppService` takes `kbToolCount func() int` (3a.4-2), read on every use: the container passes the ragx manifest's cached KB tool count (4 until the manifest has been read).
- `SetAgentSources` checks in order: the Agent exists in the org (`AGENT_NOT_FOUND`), every id is one of the org's sources (`INVALID` on `sourceIds`; another org's id looks unknown), none belongs to a deleted app (`APP_NOT_FOUND`), and `kbToolCount` + the active non-off tools of the sources fits `maxTools` (`TOO_MANY_TOOLS`). It dedupes the ids, replaces the rows in one transaction and audits `agent.tool_sources.changed`.
- `AgentSources` returns the ids with the `toolCount` the cap is checked against and `maxTools`. MCP tools count toward that cap only when offered (not `off`, not waiting for review, not missing: R18). `OfferedTools` is what the chat toolset builder offers an Agent; it sorts by app slug and tool name, the builder applies its own order.
- `ListToolCalls` and `List` take `pagination.Params`, read `params.Fetch()` rows and return a `pagination.Page`; the service no longer knows the page bounds (the controller applies them).

M3b 3b.2-3: `UpdateTool` branches on the tool's source kind. An MCP or Composio tool skips the manifest checks: the tool row is locked (`GetExternalForUpdate`, so a sync of its server cannot interleave), `public: true` is `NOT_SUPPORTED_FOR_SOURCE` (R14), `reviewed: true` or any policy PATCH (even to the current value) clears `needs_review` and writes `tool.reviewed` (metadata `{toolId, via: reviewed|policy}`; a tool that was not waiting writes nothing), `reviewed: false` is `INVALID`, and `reviewed` on an App tool is `NOT_SUPPORTED_FOR_SOURCE`. The returned `ToolView.ModelName` is computed over all tools of the server (`mcpmodel.ModelToolNames`). `TOOL_NEEDS_REVIEW` is never returned here; only a run uses it (R16).

App list cursors validate their decoded UUID before opening a transaction; a malformed id returns `VALIDATION_FAILED` on `cursor` instead of a database error.


## FB-1b collections
`CollectionService` checks the live parent, validates cursor ids, reads SQL pages and hydrates only that page with the active manifest or stored external definitions. MCP model names use all sibling names so paging cannot rename tools. Agent source page counts use the existing complete internal selection reader.

`SourceOptionService` validates kind, stored-selection scope and name/id cursor before reading, then asks its consumer-declared repository for counts/existence and one limit+1 page. `PreviewAgentSources` checks Agent/source tenancy and liveness without modifying enablement; `countSourceTools` is shared by preview, PUT cap validation and stored GET, including the existing KB count. Over-cap previews succeed so the editor can display the excess.


## Organization deletion

The source-option query validation and preview-source validation are split into focused helpers without changing validation order, defaults, enabled scopes or tool-budget preview behavior (lint-only refactor requested by the coordinator).
