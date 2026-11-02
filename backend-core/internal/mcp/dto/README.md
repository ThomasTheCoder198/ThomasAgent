# MCP DTOs

## Purpose
JSON request and response types of the MCP server routes and their conversion from the domain model. Field names follow `contracts/openapi/core.v1.yaml`.

## Entry points
- `CreateServerRequest` / `ToInput`, `PatchServerRequest` / `ToPatch` (`clearSecret`) / `ToOAuthPatch` (`oauthClientId`, write-only `oauthClientSecret`), `SecretRequest` (write-only `value`) (`server_dto.go`).
- `ServerResponse`, `NewServerResponse`, `NewServerDetailResponse` (single read and refresh result: adds `tools`, each rendered by `customapp/dto.NewToolResponse`), `NewServerResponses` (never `null`), `TestResponse` / `NewTestResponse` (`ok`, `toolCount`, `errorCode`).

## Dependencies
- Uses: `mcp/model`, `customapp/dto` (the shared tool JSON), `platform/mcpx`
- Used by: `mcp/controller`

## Run & test
```bash
cd backend-core
go test ./internal/mcp/controller -count=1
```

## Conventions
- `hasSecret` says whether a secret is stored; the value and the secret id never appear. `lastErrorCode` is `""`, `lastCheckedAt` is `null` or a timestamp, `headerName` is present only for the `header` auth kind and `oauthClientId` only for `oauth` servers that have one (it is public; the client secret is never returned).
- `tools` is an empty list on the single read until the sync task (3b.2-3) fills it, and absent in lists.
- `OAuthStartResponse` (`oauth_dto.go`, 3b.4-2): `{authorizationUrl}`.
