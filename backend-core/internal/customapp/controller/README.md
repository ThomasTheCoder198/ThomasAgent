# Custom App controller

## Purpose
HTTP handlers for `/api/v1/orgs/{orgId}/apps`: read the request, call `AppService`, write a DTO. `RequireOrg` has already scoped the request to the org. No business rule lives here.

## Entry points
- `AppController` / `NewAppController(service, manifestMaxBytes)` (`app_controller.go`): `HandleListApps`, `HandleUploadApp`, `HandleGetApp`, `HandleDeleteApp`, `HandleActivateVersion`.

## Dependencies
- Uses: `customapp/service`, `customapp/dto`, `platform/httpx`
- Used by: `cmd/core/routes.go` (`registerOrgRoutes`)

## Run & test
```bash
cd backend-core
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
```

## Conventions
- Upload answers `201` for a new version and `200` when the same version and content were already stored.
- The body limit is `CORE_CUSTOM_APP_MANIFEST_MAX_BYTES` plus a named 4096-byte envelope allowance; a larger body is `PAYLOAD_TOO_LARGE`.
- A malformed app id is `APP_NOT_FOUND` and a malformed version id `APP_VERSION_NOT_FOUND`, like missing ones, so ids never leak through validation errors.
