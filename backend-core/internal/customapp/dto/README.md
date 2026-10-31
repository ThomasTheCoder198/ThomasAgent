# Custom App DTOs

## Purpose
JSON request and response types of the App registry routes, and their conversion from the domain model. Field names follow `contracts/openapi/core.v1.yaml`.

## Entry points
- `UploadAppRequest` (`manifest` text, `activate`) and `ToInput`.
- `AppResponse`, `AppSummaryResponse`, `AppVersionResponse`, `ToolResponse`, `AppDetailResponse` and their `New…` converters (`app_dto.go`). Lists are never `null`.
- `UpdateToolRequest` (`policy`, `public`, both optional) and `ToUpdate`; `AgentToolSourcesRequest` / `AgentToolSourcesResponse` (`sourceIds`, `toolCount`, `maxTools`); `ToolCallResponse` and `NewToolCallResponses` (metadata only: `id`, `at`, `tool`, `status`, `errorCode`, `source`, `appVersion`, `approvalId`, `channel`, `durationMs`, `runId`).

## Dependencies
- Uses: `customapp/model`
- Used by: `customapp/controller`

## Run & test
```bash
cd backend-core
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
```

## Conventions
`AppDetailResponse.audience` is the app id, the `aud` an App must accept (R10). `ToolResponse.public` is the operator's switch and `manifestPublic` the author's ceiling; `inActiveVersion` is false for a tool the active version dropped (its definition fields are then empty).
