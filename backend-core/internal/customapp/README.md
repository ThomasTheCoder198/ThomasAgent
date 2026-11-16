# Custom Apps

## Purpose

Owns the Custom App domain in core: manifests, immutable versions, the operator's tool rows, per-Agent enablement and the tool-call history (M3a). An org uploads a manifest, gets a new immutable version, activates it, sets each tool's policy and public flag, and chooses which Agents get the App. It does not decide when to call Apps (`client/` only performs a call) or build the Agent's toolset (`chat/service`, 3a.3-1).

## Entry points

- `controller/app_controller.go` — `AppController`: `GET/POST /api/v1/orgs/{orgId}/apps`, `GET/DELETE …/apps/{appId}`, `POST …/apps/{appId}/versions/{versionId}/activate`, `PATCH …/tools/{toolId}`, `GET|PUT …/agents/{agentId}/tool-sources`, `GET …/tool-calls`. Registered in `cmd/core/routes.go` (`registerOrgRoutes`, behind session, CSRF and `RequireOrg`).
- `service/app_service.go` — `AppService` (`List`, `Get`, `Upload`, `Activate`, `Delete`, `UpdateTool`, `SetAgentSources`, `AgentSources`, `OfferedTools`, `ListToolCalls`); ports `AppRepository`, `ToolRepository`, `AgentSourceRepository`, `ToolCallRepository`, `AgentReader`, `TxRunner`, `AuditWriter` are declared there.
- `repository/` — `AppRepo` (apps, tool sources, versions), `ToolRepo` (tool rows), `AgentSourceRepo` (`agent_tool_sources` and the offer join) and `ToolCallRepo` (the `tool.call` audit rows): SQL only, every query filters `tenant_id` from ctx.
- `dto/app_dto.go` — request and response shapes.
- `manifest/` — schema copy and `manifest.Parse`: YAML to a validated, defaulted `appmodel.Manifest` plus content hash.
- `model/` — manifest, app, version, tool and view types; policy, model-visible tool names, fingerprints.
- `client/` — `AppClient`: one signed, SSRF-guarded tool call with the retry and response rules (see its README).

## Dependencies

- Uses: `contracts/` (schema, error codes), `platform/outbound` (static URL check; the guarded transport of `client/`), `platform/ragx` (scope keys), `platform/audit`, `platform/postgres`, `auth/middleware` (the session user, for the audit actor).
- Used by: `cmd/core` (wiring) and, later in M3a, the chat toolset builder (`OfferedTools`) and the approval path.

## Rulings in short

- **R14** manifest validation: closed schemas, local `$ref` only, scope keys refused, limits from `CustomAppConfig`.
- **R15** versions are immutable: same version and same hash is `200` and changes nothing; same version and a different hash is `409 APP_VERSION_EXISTS`. The first version of an app is activated; a later one only with `activate: true` or through the activate route (rollback is activating an older version).
- **R16** tool rows are keyed by `(source, name)` and survive versions. Activation inserts new tools with `DefaultPolicy` and `public=false`; a changed definition that is no longer `readOnly` cannot stay `auto` (becomes `ask`, audit `tool.policy.changed`); a manifest that is not `public` switches `tools.public` off (audit `tool.public.changed`). It never makes a policy more permissive. A tool the active version dropped keeps its row and is never offered.
- **R17** a new app is enabled for no Agent; `PUT …/tool-sources` replaces an Agent's set, and the KB tools plus the enabled apps' active non-off tools may not exceed `CORE_CHAT_MAX_TOOLS` (`TOO_MANY_TOOLS` on `sourceIds`). Deleting an app removes it from every Agent.

## Behaviour worth knowing

- The slug is the manifest `id`. The same slug in two orgs is two apps; a deleted app's slug starts a new app; a live duplicate that races past the lookup is `CONFLICT` with field `id` `TAKEN`.
- `Upload` and `Activate` lock the app row (`SELECT … FOR UPDATE OF a`) so they run one at a time per app. Activation reads the version back from the database, so a fingerprint is always compared as stored against as stored.
- Audit rows (`app.version.uploaded`, `app.version.activated`, `app.deleted`, `tool.policy.changed`, `tool.public.changed`) are written in the same transaction; the actor is `user:<session user id>` (`system` without a session user). An idempotent re-upload writes none.
- The response `audience` is the app id: the `aud` an App must accept in core's App tokens (R10).
- `app_versions.manifest` stores `json.Marshal(appmodel.Manifest)` (camelCase tags); renaming a tag in `model` changes the stored form and every fingerprint.

## Run & test

From the repository root:

```bash
task gen
task test:contracts
cd backend-core
go test ./internal/customapp/... -count=1
# Docker Desktop running; Git Bash
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
go test ./cmd/core -run 'TestOpenAPI|TestRoutes' -count=1
```

- `PATCH …/tools/{toolId}` needs `policy` and/or `public`; `public: true` needs the active manifest to declare the tool public (`NOT_PUBLIC_IN_MANIFEST`). It locks the app row like an activation does, so a change cannot interleave with R16 narrowing. A value that is already set audits nothing; each change audits `tool.policy.changed` / `tool.public.changed` with `{toolId, from, to, reason: operator}`.
- Soft delete (`apps.deleted_at`) cascades nothing, so every path that offers, enables or changes a tool joins live apps: a deleted app's tool is `TOOL_NOT_FOUND`, its source is `APP_NOT_FOUND` on `PUT …/tool-sources`, and `OfferedTools` skips it.
- `OfferedExternalTools` (M3b 3b.3-1) is the MCP counterpart: enabled `mcp` sources whose server is not deleted, tools with policy not `off`, `needs_review = false` and `missing = false`. The model-visible name is computed in the service over every tool of the server (offered or not), so it matches the operator's tool list; those tools also count toward `CORE_CHAT_MAX_TOOLS` in `SetAgentSources` / `AgentSources`.
- `OfferedTools` is one SQL join (`agent_tool_sources` → `tool_sources` → live `apps` with an active version → `app_versions` → `tools` with policy not `off`); the tool's definition is read out of the stored manifest in SQL (`jsonb_path_query_first`), and a tool the active version dropped yields no row.
- `GET …/tool-calls` reads `audit_events` rows with `action = 'tool.call'` of the org, newest first (`created_at DESC, id DESC`), keyset-paged by an opaque cursor (base64url of `created_at|id`); `appId` filters `metadata->>'appId'`. The page size defaults to `CORE_CUSTOM_APP_TOOL_CALLS_PAGE_LIMIT`; a limit above `…_PAGE_MAX` is a 400 (it used to be capped). Rows carry metadata only (R20). Nothing writes `tool.call` rows until 3a.3; the route reads whatever is there.
- The per-Agent tool cap needs the KB tool count: `NewAppService` takes `kbToolCount` (the container passes the constant `kbToolCountStatic = 4`; 3a.4-2 replaces it with the ragx manifest's count) and `maxTools` (`CORE_CHAT_MAX_TOOLS`).

## Common failures

- Generated schema is stale → edit the source in `contracts/` and run `task gen`.
- `404 NOT_FOUND` on every app route → the org id in the path is not a UUID, or the org is not `ready` (`ORG_NOT_PROVISIONED` is `409`).
- `400 VALIDATION_FAILED` with `URL_NOT_ALLOWED` on a dev manifest → an `http://` or private `baseUrl` must be listed in `CORE_CUSTOM_APP_PRIVATE_ALLOWLIST` as exact `host:port`.
- A duplicate-key error on a test manifest → the helper added a line the manifest already has (`readOnly`, `public`).


## FB-1b collections
Detail HTTP responses contain metadata only. Collections live at `apps/{id}/tools`, `apps/{id}/versions`, `mcp-servers/{id}/tools`, `composio/tools`, and paged GET `agents/{id}/tool-sources`. All use the shared parser and name/id keysets (version string/id for versions). PUT agent sources still replaces and returns the full selection. Runtime methods remain unpaged internally.

Server-paged Agent source options: `GET agents/{agentId}/source-options` takes required `kind`, literal case- and accent-insensitive `q`, stored-selection `scope` (all/enabled/attention), cursor and limit. `SourceOptionService` uses exactly one count query (including Agent existence) and one SQL page query; tenant context and live source joins exclude foreign/deleted sources. `meta.counts` reports all/enabled/attention for this kind and search before scope/cursor. Attention matches the picker: non-ok external status (including unknown), non-missing pending reviews, or an App without an active version. `POST agents/{agentId}/tool-sources/preview` validates a draft and returns its toolCount/maxTools without saving or rejecting an over-cap count; it shares `countSourceTools` with PUT and GET. Page counts reuse the runtime/PUT offer FROM clauses. Existing global HTTP access logging and RED middleware cover both new routes. Migration 20261113000001 enables unaccent and an immutable wrapper with explicit Vietnamese đ/Đ mapping; both name and slug use escaped folded LIKE. EXPLAIN remains sub-millisecond on the verification dataset, so no new index was added. Test: `TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestSourceOptions -count=1 -p 1`.
