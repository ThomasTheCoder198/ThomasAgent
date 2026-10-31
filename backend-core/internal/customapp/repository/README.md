# Custom App repository

## Purpose
SQL for `apps`, `tool_sources`, `app_versions` and `tools`. Every method takes the pool or a service transaction and scopes rows by the tenant in ctx, which is the org under `RequireOrg`. It holds no business rule: the service decides what to write.

## Entry points
- `AppRepo` / `NewAppRepo` (`app_repository.go`): live-app reads (`FindLiveBySlug`, `Get`, `List`), `GetForUpdate` (locks the apps row), inserts, version reads, `SetActive`, `SoftDelete`.
- `ToolRepo` / `NewToolRepo` (`tool_repository.go`): `ListBySource`, `Upsert` (keyed by source and name), `Get`, `Update`.

## Dependencies
- Uses: `customapp/model`, `platform/postgres`, `platform/tenant`, `internal/errors`
- Used by: `customapp/service` (3a.1-4); the Agent tool-source and tool settings code of 3a.1-5

## Run & test
```bash
cd backend-core
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
```

## Conventions
- A missing, deleted or foreign app is `APP_NOT_FOUND`; a version id of another app is `APP_VERSION_NOT_FOUND` (`GetVersion` filters by app); a missing or soft-deleted tool is `TOOL_NOT_FOUND`.
- A duplicate live slug in one org is `CONFLICT` with field `id` `TAKEN`; a duplicate `(app, version)` is `APP_VERSION_EXISTS`.
- `SoftDelete` sets `deleted_at` and removes the app's source from every Agent; versions and tool rows stay. Tool reads and writes exclude tools of a soft-deleted app.
- `ListVersions` leaves manifests out (a manifest can be 256 KB); `FindVersion` and `GetVersion` include them.
- `app_versions.manifest` is `json.Marshal(appmodel.Manifest)`.
- `Upsert` scopes its conflict update by tenant as well as its insert: a foreign source/name collision returns `TOOL_NOT_FOUND` without changing the row.
