# Custom App repository

## Purpose
SQL for `apps`, `tool_sources` (rows of every kind: an MCP server's source is inserted here, its `mcp_servers` row by `mcp/repository`), `app_versions`, `tools`, `agent_tool_sources` and the `tool.call` rows of `audit_events`. Every method takes the pool or a service transaction and scopes rows by the tenant in ctx, which is the org under `RequireOrg`. It holds no business rule: the service decides what to write.

## Entry points
- `AppRepo` / `NewAppRepo` (`app_repository.go`): live-app reads (`FindLiveBySlug`, `Get`, `GetBySource`, `List`), `GetForUpdate` (locks the apps row), inserts, version reads, `SetActive`, `SoftDelete`.
- `ToolRepo` / `NewToolRepo` (`tool_repository.go`): `InsertSource` (a `tool_sources` row of a kind without an app row: `mcp`, `composio`), `ListBySource`, `Upsert` (keyed by source and name), `Get`, `Update`, `SourceOfTool` (the live App id and active version, or the live MCP server id and slug, and the tool's own name behind a tool row; `found=false` for another org's tool or a deleted App or server; `ChatStore` uses it so the audit row of a closed approval names the App or server).
- `AgentSourceRepo` / `NewAgentSourceRepo` (`agent_source_repository.go`): `List`, `Replace` (delete and insert, in the caller's transaction), `DeleteForSource` (takes a source off every Agent; used when an MCP server is deleted), `SourceStates` (which ids are this tenant's sources and whether they are live: an app source while its app is, an MCP source while its server is not deleted), `OfferedExternalForSources` and `OfferedExternalForAgent` (the MCP offer join: live server, policy not `off`, not `needs_review`, not `missing`; every tool name of the server comes along as `SiblingNames` for the service to name collisions; then the Composio join over `composio_connections` with the same filters, where the source id stands in for the server id, slug `composio`, and the org's `toolkits` ride along for the audit row), `OfferedForSources` and `OfferedForAgent` (the offer join; the tool's definition comes out of the stored manifest with `jsonb_path_query_first`).
- `ToolCallRepo` / `NewToolCallRepo` (`tool_call_repository.go`): `List` of `tool.call` audit rows, newest first, strictly older than an optional `(created_at, id)` position, optionally of one app (`metadata->>'appId'`). The action is spliced into the SQL as a constant so the partial index `idx_audit_events_tool_calls` applies.

## Dependencies
- Uses: `customapp/model`, `platform/postgres`, `platform/tenant`, `internal/errors`
- Used by: `customapp/service`

## Run & test
```bash
cd backend-core
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
```

## Conventions
- Source replacement locks the tenant's Agent row first, then selected app rows in id order through `SourceStates`. Locks stay held in the service transaction through validation, replacement and audit, preventing merged concurrent PUTs and enable/delete races. `SourceStates` also locks the MCP server rows of the sources (after the apps, by id), so a server delete in flight finishes its Agent cleanup before a PUT can read the source as live.
- A missing, deleted or foreign app is `APP_NOT_FOUND`; a version id of another app is `APP_VERSION_NOT_FOUND` (`GetVersion` filters by app); a missing or soft-deleted tool is `TOOL_NOT_FOUND`.
- A duplicate live slug in one org is `CONFLICT` with field `id` `TAKEN`; a duplicate `(app, version)` is `APP_VERSION_EXISTS`.
- `SoftDelete` sets `deleted_at` and removes the app's source from every Agent; versions and tool rows stay. Tool reads, writes and `ListBySource` exclude tools of a soft-deleted app or MCP server (`liveSourceClause`).
- `ListVersions` leaves manifests out (a manifest can be 256 KB); `FindVersion` and `GetVersion` include them.
- `app_versions.manifest` is `json.Marshal(appmodel.Manifest)`.
- The offer join keeps live apps with an active version, tools whose policy is not `off` and tools the active version still declares; another tenant's agent or source id matches nothing. `SourceStates` reports only this tenant's sources, so another org's id is indistinguishable from an unknown one.
- Every `ON CONFLICT … DO UPDATE` on a tenant table carries a tenant predicate; `Replace` uses `DO NOTHING` on `(agent_id, source_id)` (a concurrent identical PUT).
- `Upsert` scopes its conflict update by tenant as well as its insert: a foreign source/name collision returns `TOOL_NOT_FOUND` without changing the row.

`ToolRepo.SetPolicyAlwaysAllow` is the "always allow" of an approval (OD-3): an `ask` tool of a live app in the caller's org becomes `auto`, in the caller's transaction (`ChatStore.BeginContinuation`). It reports `changed=false` when the tool or its app is gone, belongs to another org, or is no longer `ask` (an operator's `off` or `auto` is never overridden).

M3b 3b.2-3: tool rows also read `needs_review`, `missing` and the source kind. `ListBySourceWithDetails` and `GetExternalForUpdate` (row lock) return `ExternalToolRow` with the stored definition and the MCP server id and slug. `UpsertExternal` is the sync's write: a new row takes the caller's policy and `public=false`; an existing row keeps the operator's policy, `public` and id and takes the new definition, fingerprint, `needs_review` and `missing` (it never goes through `Upsert`, whose conflict clause overwrites policy). `MarkReviewed` clears `needs_review` and reports whether it changed anything. `tools.missing` comes from migration `20261102000002`.


## FB-1b collections
`CollectionRepo` bounds collection rows in SQL by `(name,id)` / `(version,id)` using limit+1 requested by the service. Parent lookup enforces the tenant and live source. MCP sibling names are read without full definitions to preserve model-name collision handling across page boundaries.

`SourceOptionRepo` returns source-picker metadata/counts in two queries total, ordered by `(name,id)` and scoped by the context tenant. Shared `offeredAppFrom`, `offeredMCPFrom`, `offeredComposioFrom` clauses supply both runtime offer reads and grouped picker tool counts; review counts exclude missing tools. Counts apply the same literal folded LIKE name/slug query before scope/cursor, and include the Agent existence check even for an empty result. No per-source requests or tool definitions in Go are needed.

Source-option name/slug matching uses `public.f_unaccent_fold` on both fields and the escaped LIKE pattern, ignoring case and Vietnamese accents (including đ/Đ). The unaccent extension is installed by migration 20261113000001; counts and pages share the same predicate.
