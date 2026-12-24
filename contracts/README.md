# Contracts

## Purpose

The core contract also documents `/widget/` HTML and static asset routes, served
exclusively by the widget listener; generated Postman and TypeScript reflect them.

Single source for error codes and shared schemas used by the Go core, Python RAG app, and frontend. Owns catalog validation, core OpenAPI, deterministic Postman generation, and route drift checks in core tests.

## Entry points
- `errors.yaml` — authoritative error codes, HTTP statuses, retryability, and VI/EN messages.
  Includes authentication and LLM provider catalog errors (`INTERNAL_TOKEN_INVALID` stays registered but is unused since M1.2) and the M1.3 ingest and retrieval codes (`INGEST_CONTENT_CHANGED`, `INGEST_PARSE_FAILED`, `INGEST_NO_TEXT`, `INGEST_EMBEDDING_MISMATCH`, `KB_NODE_NOT_FOUND`).
  M3a adds the Custom App codes: `APP_NOT_FOUND`, `APP_VERSION_NOT_FOUND`, `APP_VERSION_EXISTS`, `APP_UNAVAILABLE`, `APP_DESTINATION_REJECTED`, `APP_RESPONSE_INVALID`, `APP_TOOL_FAILED`, `TOOL_NOT_FOUND`, `TOOL_APPROVAL_NOT_FOUND`, `TOOL_APPROVAL_CLOSED`, `TOOL_APPROVAL_DENIED`, `TOOL_APPROVAL_EXPIRED` and `RUN_TOOL_ABORTED`.
- `permissions.json` — the org permission catalog: actions, groups (`<group>.<action>` codes with VI/EN labels), explicit `requires`, quick presets and the app proxy prefix table. `permissions.schema.json` is its JSON Schema (editor aid; `internal/permissiongen` enforces the same rules and more, such as known codes in `requires`, presets and `appProxy`). `task gen` writes `backend-core/internal/platform/permission/codes_gen.go` and `frontend/lib/permissions/catalog.gen.ts`; each side has a drift test that reads this file.
  The member error codes `AUTH_NOT_INVITED`, `MEMBER_NOT_FOUND`, `MEMBER_ALREADY_EXISTS` and `MEMBER_IS_PLATFORM_ADMIN` live in `errors.yaml`; "member lacks permission" reuses `FORBIDDEN`.
- `request-id.json` — the `X-Request-Id` header, its pattern and prefixes, with valid/invalid examples. There is no
  generator: Go (`backend-core/internal/platform/requestid`), Python (`ragx/.../platform/request_id.py`) and
  TypeScript (`frontend/lib/api/request-id.ts`) copy the values and each has a test that reads this file.
- `app-token.json` — generated App-token test vector (trusted key, ragx `valid` tokens, invalid tokens with the rejection
  reason, and `customApp` tokens with `aud`, `ch` (`app`, `widget`, `mcp`), `aid`, `vid` that ragx never reads, and `customAppInvalid` tokens whose `ch` lacks its required `vid`). Built by `cmd/apptokengen` from `internal/apptoken`; ragx's verifier and core's signer test against it.
- `app-manifest.schema.json` — JSON Schema 2020-12 for a Custom App manifest (M3a). `task gen` copies it to `backend-core/internal/customapp/manifest/app-manifest.schema.json`, which core embeds and never edits; a core drift test (task 3a.1-3) fails when the copy drifts. Extra rules the schema cannot express (closed nested objects, `$ref` only `#/$defs/…`, depth, scope keys) are checked by the core validator.
- `app-contract.md` — the developer contract for a Custom App: manifest, call request, `Idempotency-Key`, App token and JWKS, responses, errors, timeouts and security.
- `examples/app-manifest.valid.yaml` — a valid manifest; it is also the sample app's manifest.
- `kb-upload.json` — Knowledge Base upload limits and accepted extensions (`maxFileBytes`, 50 MB since 2026-10-11, and `extensions`). Ragx enforces them; the frontend validates
  with them. Each side has a test that fails when it drifts.
- `openapi/ragx.v1.yaml` — the ragx `/v1` API that only core calls (App token per request). File bytes never pass through it: upload is presign (`createUpload`), a browser POST to MinIO, then `confirmUpload`; download is `getDownloadUrl`. `HEAD` on a GET route is served but not documented. The four KB tools are documented below.
- `npm run gen:ragx-types` — `openapi-typescript` turns `openapi/ragx.v1.yaml` into `frontend/lib/ragx/api.gen.ts` (run by `task gen`, never edited). It lives here, not in `frontend/`, because its peer dependency `typescript ^5` conflicts with the frontend's TypeScript 6; `typescript@5.9.3` is pinned in this package only.
- `cmd/errorcodegen` — command invoked by `task gen`.
- `internal/errorcodegen` — catalog parser and Go, Python, and TypeScript renderers.
- `cmd/permissiongen`, `internal/permissiongen` — permission catalog parser and Go and TypeScript renderers (golden tests in `testdata/`, refresh with `UPDATE_GOLDEN=1`).
- `internal/genfile` — writes and gofmts the generators' output files.
- `openapi/core.v1.yaml` — source of truth for the core HTTP API.
- `postman/postprocess.mjs` — adds collection scripts and orders the generated request flow.

## Dependencies
- Uses: `gopkg.in/yaml.v3` v3.0.1; tests use `github.com/stretchr/testify` v1.12.1.
- Tooling: Node 24.21.0; pinned Redocly CLI, openapi-to-postmanv2, and Newman in `package.json`.
- Used by: `backend-core`, `ragx`, and `frontend` through generated catalogs.

## Run & test

Install contract tooling once with `npm ci` from this folder. From the repository root, with Go 1.27.1 and Node 24.21.0 on PATH:

```bash
task gen
task test:contracts
task api-test
```
For a fresh test run from this folder:
```bash
go mod tidy
go test ./... -count=1
go vet ./...
```

## Conventions

OpenAPI is the source of truth for the core API. `task gen` validates it and regenerates the Postman collection; never edit the collection by hand. `task api-test` runs it with Newman.
Both OpenAPI files are linted by `task gen`. Ragx's FastAPI routes are checked against `ragx.v1.yaml` by `ragx/tests/unit/test_openapi_contract.py`.
The login contract documents all three attempt budgets, the intentional email-global lockout and 429 `Retry-After`. Session authentication uses database expiry time. These hardening changes preserve request/response schemas and error codes.
JSON request bodies require `Content-Type: application/json` (charset parameters are allowed).
Missing, malformed or other content types return catalog `ATTACHMENT_FAILED` (422).
Unknown fields and malformed JSON return `VALIDATION_FAILED` (400). The stricter body
decoding is a breaking change for callers that previously sent other media types or extra fields.
API tests require a running core and owner credentials. Export `CORE_AUTH_OWNER_EMAIL` and `CORE_AUTH_OWNER_PASSWORD` to use a disposable test server, or fall back to the local compose environment. `CORE_API_TEST_BASE_URL` overrides the default `http://localhost:8080`.
The API test assigns `chat.fast` and verifies that deleting its model/provider returns conflict; use a disposable development database. The programmatic runner passes credentials through environment values and prints only assertion counts and failed check names.
Never edit generated files. Add an error code to `errors.yaml` first, then run `task gen`.
Catalog version is 1; codes use UPPER_SNAKE and must be unique. HTTP statuses are 400–599 and both localized messages are required.
The parser sorts entries by code so generated output is deterministic. Renderers emit UTF-8 with LF line endings.
Three files are generated: `backend-core/internal/errors/errors.go` (canonical Go definitions),
`ragx/src/thomas_ragx/platform/error_codes_gen.py`, and `frontend/lib/errors/codes.gen.ts`.
The canonical Go file defines immutable named errors such as `errors.ErrNotFound` and
maps codes to `ErrorDefinition{HTTPStatus, Retryable, MessageVI, MessageEN}` through `LookupDefinition`.
There is no second Go message catalog or mutable global error instance.
Python exposes `ErrorDefinition.http_status` and `ERROR_DEFINITIONS`; TypeScript exposes
`errorDefinitions` with `httpStatus`. See the [glossary](../docs/glossary.md) for shared terminology.

The four M1.3 tool operations are POST `/v1/tools/kb_search`, `/kb_outline`, `/kb_read_section`, and `/kb_list_documents`. Tokens require the matching `tool:<name>` scope and `kb` claim. Requests are closed and camelCase. Manifest entries contain `name`, `description`, `inputSchema`, `timeoutMs`, `failureMode`, and `public`; schemas are generated from the DTOs and timeouts use runtime config.

## Common failures
- Invalid catalog → malformed YAML, duplicate code, unsupported version, invalid status, or missing message → correct `errors.yaml` and rerun generation.
- Golden mismatch → output differs from the fixtures → inspect the diff; regenerate an intentional change with the generator tests described in [the renderer README](internal/errorcodegen/README.md).
- Missing dependency checksum → dependencies have not been resolved → run `go mod tidy`.
- Missing Node tooling → contract dependencies have not been installed → run `npm ci` in this folder.
- Newman expected-status failure → an endpoint failed the authenticated flow → inspect its status and the core trace; do not accept an unauthorized response as success.

Ragx KnowledgeBaseWrite includes optional `describeImages` (default false), and KnowledgeBase responses require that snapshot. Run `task gen` after changes; this regenerates the core ragx client and frontend API types.

Core Role accepts only chat.default, chat.fast, vision and decision; agent override schemas accept chat.default, chat.fast and vision. eval_judge remains ledger-only. Regenerate core types and Postman with npm run gen:core-types and npm run gen:postman when working alongside ragx contract changes.

## x-status: planned
The route drift test understands `x-status: planned` for operations documented before registration and skips those in its stale-path check. No operation carries the marker now: the four `/mcp-keys` operations (Agent MCP server, tag `MCP keys`) are registered, like the other MCP, OAuth, Composio and public widget routes. Remove the marker whenever its route is implemented. Go spells the `llm`, `mcp` and `oauth` words of an error code in initialism casing (`ErrMCPOAuthFailed`).

## Selectable model caching
Core `/models` documents provider-filtered Redis snapshots of persisted selectable models, DB-only refills and Redis-error fallback. Provider sync refreshes after DB commit; provider Test changes neither persisted models nor the cache. The response and cursor envelope remain the shared `ModelList` / `PageMeta` contract.


Public widget history preserves text, snippet/viewer citation locators, reduced tool state and metadata.runId under R9. Conversation lists default to and are bounded by CORE_WIDGET_CONVERSATIONS_LIST_LIMIT (20).

Agent tool-source picking: `GET /api/v1/orgs/{orgId}/agents/{agentId}/source-options` adds required kind, literal case- and accent-insensitive name/slug search (including Vietnamese đ/Đ → d), stored-selection scopes and shared cursor/limit. AgentSourceOptionsMeta combines PageMeta with per-kind/search counts. `POST .../tool-sources/preview` shares AgentToolSourcesRequest and returns an unsaved tool budget. Attention and search folding rules are explicit in the operation description and q parameter. Regenerate via `task gen`; both routes remain under Custom Apps and reuse existing catalog errors.


## Organization deletion

Organization deletion: core DELETE /api/v1/orgs/{orgId}?confirmName=<exact name> returns 202 deleting, with ORG_NOT_DELETABLE for default and ORG_DELETING on scoped calls. Ragx DELETE /v1/orgs/{orgId} uses org:provision, accepts only the signed oid matching the path, returns 202 while its durable purge runs and 404 when gone; core polls by repeating DELETE and does not touch ragx storage.


Postman generation now pins required kind and toolkit slug examples to avoid faker drift. The shared smoke collection tests DELETE with a wrong confirmation (400); successful hard deletion is verified by the dedicated integration and real-stack UI evidence.


## Organization restore window (2026-11-14)

Organization DELETE is now restorable; the core contract defines deleted=true listing, restore, lifecycle timestamps and retention seconds. Ragx DELETE retains hard-purge semantics and is called only after the core restore window.

## Agent MCP keys
The `MCP keys` tag documents the operator API for per-Agent MCP bearer keys. The secret appears only in the `201` response of `createAgentMcpKey`. Seven `MCP_*` codes cover key, server and budget errors (`MCP_KEY_INVALID` is the single 401 for every authentication failure). App tokens gain channel `mcp`, where `vid` carries the key id.

M5 attachment contracts: `chat-attachment.json` defines limits and dotted extensions shared with KB upload. App-token `attachment[]` and `attachmentInvalid[]` hold the cv UUID and required-conversation vectors separately from legacy verifier cases until attachment support lands. Scopes: `attachment:read`, `attachment:write`, `tool:attachment_search`. Core attachment and Google operations carry `x-status: planned`; remove it when each route is registered. AgentCreate and AgentPatch accept attachmentPolicy; AgentInput names the shared input contract.

Google callback uses the web origin through the Next rewrite: CORE_GOOGLE_REDIRECT_URL defaults to http://localhost:3000/api/v1/google/oauth/callback; CORE_GOOGLE_CONNECTED_URL defaults to http://localhost:3000/google/connected. Save-to-KB returns SavedToKb; attachment citations use optional attachmentId and omit kbId (or use an empty value). GoogleConnection.configured is required; Picker credentials include expiresAt.

Attachment previews: `GET /api/v1/orgs/{orgId}/conversations/{conversationId}/attachments/{attachmentId}/image` returns bounded PNG/JPEG bytes with the stored media type, inline disposition and nosniff. `GET` on the sibling `/content` returns `{mode, markdown, pageCount, truncated}` in the shared envelope; indexed null markdown passes through. Both enforce conversation ownership before ragx, refuse expired/deleted files (404), and require ready status (409 otherwise). Non-image byte requests return catalog `ATTACHMENT_FAILED` (422). Both use `Cache-Control: private, max-age=<CORE_ATTACHMENT_IMAGE_CACHE_MAX_AGE>` (seconds, default 300); content truncates at the last newline within `CORE_ATTACHMENT_PREVIEW_MAX_BYTES` (default 2097152), falling back to a UTF-8 boundary for a single long line. Image reads reuse `CORE_ATTACHMENT_IMAGE_MAX_BYTES`. Metrics add fixed `image` and `content` route labels; existing HTTP middleware and ragx caller log request_id and duration_ms without bytes.
