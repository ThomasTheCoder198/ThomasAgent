# Custom Apps

## Purpose

Owns the Custom App domain in core: manifests, immutable versions, the operator's tool rows and (in 3a.1-5) per-Agent enablement (M3a). An org uploads a manifest, gets a new immutable version, activates it, and later sets each tool's policy. It does not call Apps (`client/`, 3a.2-4) or build the Agent's toolset (`chat/service`, 3a.3-1).

## Entry points

- `controller/app_controller.go` — `AppController`: `GET/POST /api/v1/orgs/{orgId}/apps`, `GET/DELETE …/apps/{appId}`, `POST …/apps/{appId}/versions/{versionId}/activate`. Registered in `cmd/core/routes.go` (`registerOrgRoutes`, behind session, CSRF and `RequireOrg`).
- `service/app_service.go` — `AppService` (`List`, `Get`, `Upload`, `Activate`, `Delete`); ports `AppRepository`, `ToolRepository`, `TxRunner`, `AuditWriter` are declared there.
- `repository/` — `AppRepo` (apps, tool sources, versions) and `ToolRepo` (tool rows): SQL only, every query filters `tenant_id` from ctx.
- `dto/app_dto.go` — request and response shapes.
- `manifest/` — schema copy and `manifest.Parse`: YAML to a validated, defaulted `appmodel.Manifest` plus content hash.
- `model/` — manifest, app, version, tool and view types; policy, model-visible tool names, fingerprints.
- Later in M3a: `client/` (3a.2-4).

## Dependencies

- Uses: `contracts/` (schema, error codes), `platform/outbound` (static URL check), `platform/ragx` (scope keys), `platform/audit`, `platform/postgres`, `auth/middleware` (the session user, for the audit actor).
- Used by: `cmd/core` (wiring) and, later in M3a, the tool runtime and the Agent tool-source routes.

## Rulings in short

- **R14** manifest validation: closed schemas, local `$ref` only, scope keys refused, limits from `CustomAppConfig`.
- **R15** versions are immutable: same version and same hash is `200` and changes nothing; same version and a different hash is `409 APP_VERSION_EXISTS`. The first version of an app is activated; a later one only with `activate: true` or through the activate route (rollback is activating an older version).
- **R16** tool rows are keyed by `(source, name)` and survive versions. Activation inserts new tools with `DefaultPolicy` and `public=false`; a changed definition that is no longer `readOnly` cannot stay `auto` (becomes `ask`, audit `tool.policy.changed`); a manifest that is not `public` switches `tools.public` off (audit `tool.public.changed`). It never makes a policy more permissive. A tool the active version dropped keeps its row and is never offered.
- **R17** a new app is enabled for no Agent; deleting an app removes it from every Agent (enablement routes: 3a.1-5).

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

## Common failures

- Generated schema is stale → edit the source in `contracts/` and run `task gen`.
- `404 NOT_FOUND` on every app route → the org id in the path is not a UUID, or the org is not `ready` (`ORG_NOT_PROVISIONED` is `409`).
- `400 VALIDATION_FAILED` with `URL_NOT_ALLOWED` on a dev manifest → an `http://` or private `baseUrl` must be listed in `CORE_CUSTOM_APP_PRIVATE_ALLOWLIST` as exact `host:port`.
- A duplicate-key error on a test manifest → the helper added a line the manifest already has (`readOnly`, `public`).
