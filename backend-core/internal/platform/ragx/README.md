# ragx caller

## Purpose
The only way core calls ragx: the generated client (`client_gen.go`, oapi-codegen v2.8.0 from `contracts/openapi/ragx.v1.yaml`) wrapped by `Caller`, which signs an App token per call, sends `X-Request-Id`, maps errors and logs one "ragx call" line.

## Entry points
- `Caller.ImportKBFile(ctx, kbID, input)` sends the Google export import payload under `kb:write` with a signed `kb` claim and the context org. The short-lived Google token is a JSON body field only; call logs record neither body nor export URL.
- `NewRagxCaller(cfg, signer, recorder, log, toolLog)` builds the caller; `TokenSigner` is satisfied by `apptoken.Signer`.
- `CallTool` runs a signed ragx tool POST and returns its `data` member and validated `X-Ragx-Trace-Id`; `GetKnowledgeBase` checks the KB belongs to the org.
- `Caller.ProvisionOrg` is the typed call, bounded by `CORE_RAGX_REQUEST_TIMEOUT`.
- `Caller.GetManifest(ctx)` reads ragx's App manifest (`GET /v1/manifest`, scope `kb:read`, the context's org as `oid`) and returns its `data` member for `manifest.Parse`. It caps the entire response envelope at `CORE_RAGX_MAX_RESPONSE_BYTES` before decoding, including chunked responses; missing or null data is `RAGX_UNAVAILABLE`.
- `KBManifest` (`manifest.go`, M3a 3a.4-2): `NewKBManifest(fetch, ttl, now, log, opts...)` caches that manifest for `CORE_RAGX_MANIFEST_TTL`. `Tools(ctx)` returns the KB tools the manifest declares that core knows (`kb_search`, `kb_outline`, `kb_read_section`, `kb_list_documents`; another name is ignored with `ragx manifest tool ignored`) and whether they came from a manifest. Refreshes are single-flight under a mutex and parsed by `manifest.Parse` (`WithManifestLimits` passes `CORE_CUSTOM_APP_MANIFEST_MAX_BYTES`; `RequireService` is always false). A failed fetch (`ragx manifest unavailable`) or an invalid document (`ragx manifest invalid`) keeps the last good copy; before the first good copy `Tools` returns `(nil, false)` and the chat run uses its embedded definitions. A failed refresh still waits for the TTL before the next try, so a down ragx adds no request timeout to every run. The fetch keeps the caller's tenant and request id but not its cancellation (a Stop must not poison the shared cache). `Count()` is the cached tool count and never fetches.
- `jobs.go` (M4.2): `ListDeadLetters(ctx, limit)`, `ReplayDeadLetters(ctx, stream, entryIDs)`, `DiscardDeadLetter(ctx, stream, entryID)` and `IngestSummary(ctx)` call ragx's `/v1/jobs/*` under scope `jobs:admin` with the context's org as `oid` and no `kb`. `ListDeadLetters` sends no `stream` filter, so ragx answers every stream it knows in one call. `ReplayDeadLetters` takes a nil `entryIDs` for "all" (wire `null`) and a non-nil slice, even an empty one, for exactly those entries. `StreamIngestRequested` and `StreamKBPurgeRequested` are ragx's stream names. The discard call expects a 204 with no body.
- Header names and the Idempotency-Key format come from `httpx`, not local copies.
- `Caller.Forward(ctx, ForwardRequest)` is the generic data plane behind the app proxy: it uses the route's deadline and caps the response at `CORE_RAGX_MAX_RESPONSE_BYTES`. Core never retries it itself; see the keep-alive convention below for the one resend Go's transport may do.
- The generated model `Org` is used as it is.

## Dependencies
- Uses: `apptoken`, `calllog` (`ToolLogger`), `customapp/manifest` and `customapp/model` (`KBManifest`), `scopekey` (`IsScopeKey`), `outbound.Instrument` (`outbound_*` metrics with `target="ragx"`), `config.RagxConfig`, `requestid`, `tenant`, the shared error catalog.
- Used by: `organization/service`, `appproxy/service`, `agent/service` (KB check) and the chat run loop (`CallTool`).

## Run & test
```bash
task gen:ragx-client
cd backend-core
go test ./internal/platform/ragx/... -count=1
```

## Conventions
- `oid` is `tenant.ID(ctx)`; a context without a trusted tenant fails with `ErrMissingTenant` before any request.
- `rid` equals the `X-Request-Id` sent: both come from one context value, and a context without a valid id gets a `job_` id first.
- `CallTool` signs the caller's KB as `kb` with `scp=tool:<name>`, strips scope keys from the input, and uses `CORE_RAGX_TOOL_TIMEOUT` as its ceiling (the chat run applies the manifest tool's own `timeoutMs` first). A response without a `data` member, or with `data: null`, is `RAGX_UNAVAILABLE` (`ErrRagxResponseNoData`). Each call writes a `ragx call` line and a `tool.call` event. Tool POSTs carry the repeatable marker (R-EOF).
- ragx 4xx catalog codes pass through with their details, provided the code's catalog status matches the response status.
- Typed calls: 5xx, timeouts, unreachable ragx, 401/403 (a rejected App token or scope is core misconfiguration) and unknown codes or statuses become `RAGX_UNAVAILABLE`.
- `Forward`: 2xx and catalog 4xx pass through verbatim; 401 becomes `RAGX_UNAVAILABLE`; 403 becomes `NOT_FOUND` (the route needs a scope the UI never gets); a HEAD answer (which never has a body) with any other 4xx passes through as a bare status; everything else, including a body over the cap, becomes `RAGX_UNAVAILABLE`.
- The log line carries `jti` always, and `method` and `route` (contract brace spelling) for `Forward`; never the token or a body.
- Error bodies are read up to `CORE_RAGX_MAX_ERROR_BODY_BYTES`.
- Typed calls get `CORE_RAGX_REQUEST_TIMEOUT`; `Forward` uses the caller's context, which the HTTP route bounds.
- Redirects are never followed, and no ambient proxy is used.
- Keep-alive (R-EOF): ragx's `RAG_HTTP_KEEP_ALIVE_SECONDS` (75s) must exceed core's `CORE_RAGX_IDLE_CONN_TIMEOUT` (60s), so core closes an idle connection before ragx does. For a ragx restart or deploy, `Forward` marks the POSTs that are safe to send twice (`knowledge-bases/{kbId}/files/{fileId}/confirm`, idempotent by fileId per ruling P10, and `tools/{name}`) with a nil `Idempotency-Key` entry: Go's transport then resends the request once on a reused connection ragx dropped, and never writes the empty header. GET and HEAD are already resent by Go. Go resends any request that carries an Idempotency-Key, and a browser key is kept; ragx dedupes only the routes that honour it (files: confirm). Create, presign and delete are never marked.
- `ProvisionOrg` sends core's monotonic `settingsVersion`; the returned `Org.settingsVersion` is the version ragx holds after the PUT.
- Never use `ClientWithResponses`: it buffers whole bodies.
- Generated names: `OrgId` is a string and `KbId`/`FileId` are UUIDs. The OpenAPI response components are `KbFileResponse` and `KnowledgeBaseResponse`, because `oapi-codegen.yaml` sets `resolve-type-name-collisions`.

## Common failures
- `client_gen.go` stale or missing → `task gen`.
- `RAGX_UNAVAILABLE` with cause "401 APP_TOKEN_INVALID" → `CORE_APP_SIGNING_KEY_ID` or the key does not match ragx's `RAG_CORE_PUBLIC_KEYS`.
- `RAGX_UNAVAILABLE` with cause "403" → the token scope does not cover the route; check the scope used by the method.

The generated client includes M1.3 `KbSearch`, `KbOutline`, `KbReadSection`, and `KbListDocuments` operations plus manifest tool definitions.

The generated KB contract includes `describeImages` in responses and as an optional write field. Core's generic app proxy forwards the JSON unchanged; the field is owned and enforced by ragx.

`ListDeadLetters(ctx, stream, cursor, limit)` requests one stream page and returns `DeadLetterPage{Items, NextCursor}`. The cursor is ragx-owned and passes through unchanged; a null upstream `meta.page.cursor` ends pagination. Each call retains the jobs scope, tenant claim, request id, logs and RED metrics.

`FilePreview(ctx, kbID, fileID)` reads a file's parsed blocks (`GET …/files/{fileId}/preview`, scope `kb:read`). Ragx returns the `FilePreview` object without a `{data, meta}` envelope, so it uses `doJSON` directly. The widget viewer preview is its caller.


## Organization deletion

Caller.DeleteOrg uses the generated signed API client with org:provision and trusted oid. It logs/measures the outbound boundary, regards ragx 404 as completed, and treats 202 as pending so the durable core job retries. It never accesses ragx storage.

## Attachments (M5 5.2)

`attachments.go` adds the conversation-scoped calls: `PresignAttachment`, `ConfirmAttachment`, `AttachmentStatus`, `AttachmentContent`, `AttachmentImage` (bounded by a caller-given byte limit, ATTACHMENT_FAILED over it), `DeleteAttachment` (a 404 counts as deleted, so the purge job can still drop a row ragx's own sweep removed), `CopyAttachmentToKB` (the one call whose token carries both `cv` and `kb`) and `CallAttachmentSearch`. Their tokens go through `beginClaims`, which `begin` wraps: the claim `cv` is the conversation of the route or the run, set by core and never read from a model or a body; attachment scopes never carry `kb`. `CallAttachmentSearch` rebuilds the body as exactly `{query}`, whatever the model sent. The generated client is `client_gen.go` (do not edit; `task gen`).
