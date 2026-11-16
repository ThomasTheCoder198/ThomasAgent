# Custom App controller

## Purpose
HTTP handlers for `/api/v1/orgs/{orgId}/apps`, `…/tools/{toolId}`, `…/agents/{agentId}/tool-sources` and `…/tool-calls`: read the request, call `AppService`, write a DTO. `RequireOrg` has already scoped the request to the org. No business rule lives here. `SigningKeyController` publishes core's App-token public keys (the public JWKS and the Tools page list).

## Entry points
- `AppController` / `NewAppController(service, manifestMaxBytes, appLimits, callLimits)` (`app_controller.go`): `HandleListApps`, `HandleUploadApp`, `HandleGetApp`, `HandleDeleteApp`, `HandleActivateVersion`, `HandleUpdateTool` (PATCH), `HandleGetAgentToolSources` and `HandlePutAgentToolSources`, `HandleListToolCalls`.
- `SigningKeyController` / `NewSigningKeyController(keys, jwksMaxAge)` (`signing_key_controller.go`; `keys` is the consumer-declared `KeyPublisher`, satisfied by `*apptoken.Signer`): `HandleJWKS` (`GET /.well-known/jwks.json`, `JWKSPath`) and `HandleListSigningKeys` (`GET /api/v1/apps/signing-keys`, `SigningKeysPath`).

## Dependencies
- Uses: `customapp/service`, `customapp/dto`, `customapp/model` (the list query), `platform/httpx`, `platform/apptoken` (the key type of `KeyPublisher`). Layer packages are imported with the domain aliases `customappservice` and `customappdto` (rule 14).
- Used by: `cmd/core/routes.go` (`registerOrgRoutes`; the JWKS route on the engine, the signing-keys route in the session group)

## Run & test
```bash
cd backend-core
go test ./internal/customapp/controller -count=1   # signing keys, no container
export DOCKER_HOST='npipe:////./pipe/docker_engine' TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE='//var/run/docker.sock' TESTCONTAINERS_RYUK_DISABLED=true
go test ./tests/integration -run 'TestCustomApp' -count=1 -p 1
```

## Conventions
- Upload answers `201` for a new version and `200` when the same version and content were already stored.
- The body limit is `CORE_CUSTOM_APP_MANIFEST_MAX_BYTES` plus a named 4096-byte envelope allowance; a larger body is `PAYLOAD_TOO_LARGE`.
- The settings bodies are closed JSON and limited to 64 KiB. `PUT …/tool-sources` without `sourceIds` is `REQUIRED` (only an explicit `[]` clears the Agent) and answers with the stored set; a PATCH with neither field is `VALIDATION_FAILED` on `body`.
- `GET …/tool-calls` validates `appId` (uuid), `limit` (integer 1..`CORE_CUSTOM_APP_TOOL_CALLS_PAGE_MAX`, default `…_PAGE_LIMIT`; out of range is `VALIDATION_FAILED`, no longer capped) and the cursor (`VALIDATION_FAILED`, `INVALID`) and answers `meta.page` `{cursor, limit}`; the cursor is null on the last page.
- A malformed tool id is `TOOL_NOT_FOUND` and a malformed agent id `AGENT_NOT_FOUND`.
- The JWKS is the bare RFC 7517 document `{"keys":[…]}` (no `{data}` envelope), `Content-Type: application/jwk-set+json`, `Cache-Control: public, max-age=<CORE_APP_JWKS_MAX_AGE seconds>`; each key is `kty OKP`, `crv Ed25519`, `x` (base64url, no padding), `kid`, `alg EdDSA`, `use sig`, with the `jwk…` literals named in `dto`. It needs no session (OD-1), so a reverse proxy must expose it to App hosts (`deploy/core/README.md`).
- `GET /api/v1/apps/signing-keys` is an ordinary session route: `{jwksPath, keys:[{kid, publicKey (standard base64), current}]}`, the current key first.
- `TestJWKS_RotationVerifiesOldAndNewTokensUntilKeyRemoval` decodes verification keys from the HTTP body and checks prepublication, the overlap and retirement. Prepublishing the next key lets cached JWKS documents refresh before signing switches; see the deployment rotation runbook.
- A malformed app id is `APP_NOT_FOUND` and a malformed version id `APP_VERSION_NOT_FOUND`, like missing ones, so ids never leak through validation errors.

## Paging
`GET …/apps` takes `cursor` + `limit` (shared `CORE_PAGINATION_*` bounds) and answers `meta.page`; the order is `slug, id`.


## FB-1b collections
`CollectionController` handles paged tool/version/source reads and lightweight app metadata. Every collection gets configured limits and `meta.page`; agent source counts describe the whole selection while `sourceIds` is one page.

`SourceOptionController.HandleList` parses shared pagination and delegates kind/search/scope validation to `SourceOptionService`; it returns the shared page envelope with typed counts. `AppController.HandlePreviewAgentToolSources` decodes the existing sourceIds DTO and delegates the read-only draft budget to AppService. Both routes inherit access logs (request_id/duration_ms), boundary error logging and RED metrics from the core router.
