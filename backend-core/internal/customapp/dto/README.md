# Custom App DTOs

## Purpose
JSON request and response types of the App registry routes, and their conversion from the domain model. Field names follow `contracts/openapi/core.v1.yaml`.

## Entry points
- `UploadAppRequest` (`manifest` text, `activate`) and `ToInput`.
- `AppResponse`, `AppSummaryResponse`, `AppVersionResponse`, `ToolResponse`, `AppDetailResponse` and their `New…` converters (`app_dto.go`). Lists are never `null`.
- `SigningKeysResponse` / `SigningKeyResponse` (`jwksPath`, `keys[{kid, publicKey, current}]`, standard base64) and `NewSigningKeysResponse`; `JWKS` / `JWK` and `NewJWKS` for the public JWK Set (`signing_key_dto.go`). They carry public keys only.
- `UpdateToolRequest` (`policy`, `public`, both optional) and `ToUpdate`; `AgentToolSourcesRequest` / `AgentToolSourcesResponse` (`sourceIds`, `toolCount`, `maxTools`); `ToolCallResponse` and `NewToolCallResponses` (metadata only: `id`, `at`, `tool`, `status`, `errorCode`, `source`, `appVersion`, `approvalId`, `channel`, `durationMs`, `runId`).

## Dependencies
- Uses: `customapp/model`, `platform/apptoken` (the `PublicKey` the signing-key converters take)
- Used by: `customapp/controller`

## Run & test
```bash
cd backend-core
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
```

## Conventions
`AppDetailResponse.audience` is the app id, the `aud` an App must accept (R10). `ToolResponse.public` is the operator's switch and `manifestPublic` the author's ceiling; `inActiveVersion` is false for a tool the active version dropped (its definition fields are then empty).

M3b 3b.2-3: `UpdateToolRequest` also takes `reviewed`. `ToolResponse` adds `source`, `needsReview`, `missing` and `annotations` (all omitted for App tools); an MCP tool reports `failureMode: "skip"`, `readOnly`/`idempotent` from the server's hints and `inActiveVersion = !missing`.

`source_option_dto.go` maps picker rows to sourceId/kind/name/slug/enabled/status/toolCount/reviewCount, with the management id and App-only hasActiveVersion. SourceCountsResponse lives in meta.counts beside the shared meta.page; ToolSourcesPreviewResponse returns only toolCount/maxTools.
