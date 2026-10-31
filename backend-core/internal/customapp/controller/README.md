# Custom App controller

## Purpose
HTTP handlers for `/api/v1/orgs/{orgId}/apps`, `…/tools/{toolId}`, `…/agents/{agentId}/tool-sources` and `…/tool-calls`: read the request, call `AppService`, write a DTO. `RequireOrg` has already scoped the request to the org. No business rule lives here.

## Entry points
- `AppController` / `NewAppController(service, manifestMaxBytes)` (`app_controller.go`): `HandleListApps`, `HandleUploadApp`, `HandleGetApp`, `HandleDeleteApp`, `HandleActivateVersion`, `HandleUpdateTool` (PATCH), `HandleGetAgentToolSources` and `HandlePutAgentToolSources`, `HandleListToolCalls`.

## Dependencies
- Uses: `customapp/service`, `customapp/dto`, `customapp/model` (the list query), `platform/httpx`. Layer packages are imported with the domain aliases `customappservice` and `customappdto` (rule 14).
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
- The settings bodies are closed JSON and limited to 64 KiB. `PUT …/tool-sources` without `sourceIds` is `REQUIRED` (only an explicit `[]` clears the Agent) and answers with the stored set; a PATCH with neither field is `VALIDATION_FAILED` on `body`.
- `GET …/tool-calls` validates `appId` (uuid), `limit` (integer >= 1; the service caps it) and the cursor (`VALIDATION_FAILED`, `INVALID`) and answers `meta.page` `{cursor, limit}`; the cursor is null on the last page.
- A malformed tool id is `TOOL_NOT_FOUND` and a malformed agent id `AGENT_NOT_FOUND`.
- A malformed app id is `APP_NOT_FOUND` and a malformed version id `APP_VERSION_NOT_FOUND`, like missing ones, so ids never leak through validation errors.
