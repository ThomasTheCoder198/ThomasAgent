# RAG API

## Purpose
Owns FastAPI construction, request tracing, error responses, and health endpoints.

## Entry points
- `app.py:create_app`: application factory; it builds every service once and wires the routers.
- `observe.py:install_request_observer`: the request middleware (request id, root span, RED metrics, access log).
- `health.py`: GET /healthz and GET /readyz.
- `orgs.py`: versioned org provisioning (`settingsVersion` is required in the body and returned).
- `knowledge_bases.py`: Knowledge Base CRUD.
- `files.py`: `POST /v1/knowledge-bases/{kbId}/uploads` (presign), `POST …/files/{fileId}/confirm`, `GET …/files/{fileId}/download-url`, file listing, deletion, retry and preview. The preview streams the typed `FilePreview` object directly, without a `{data, meta}` envelope; `HEAD` answers from a `stat` (status and `Content-Length`, no read of the object).
- `routing.py`: `api_router`, whose routes answer `HEAD` like `GET`.
- `manifest.py`: App-contract manifest, built once by `create_app` in `app.state.manifest` with the installed distribution version; requires `kb:read`.
- `jobs.py`: `jobs:admin` dead-letter list/replay/discard and org-scoped ingest summary routes.
- `services.py`: dependency access to application services.

## Dependencies
- Uses: platform config, errors, logging, and tracing.
- Used by: CLI serve command and API tests.

## Run & test
```bash
cd ragx
uv run ragx serve
uv run pytest -q tests/unit
```

## Conventions
See the [RAG service conventions](../../../README.md#conventions) for Config, credentials, shared naming, and boundary logging.

Every GET route also serves `HEAD` (`HeadCapableRoute`; FastAPI does not do it): same status and headers, no body. HEAD has no body on the wire, so a failed HEAD carries only a status. HEAD is not in the OpenAPI contract, which documents GET once.

Every `/v1` route takes a scoped `Caller` from `auth.dependencies`; services read `app.state.*_service` through `api/services.py`.
`ragx/tests/unit/test_openapi_contract.py` keeps served routes and `contracts/openapi/ragx.v1.yaml` identical.
Jobs routes take their organization only from the signed `oid` claim and return parsed identifiers rather than raw payloads. `GET /v1/jobs/dead-letters` pages newest-first across streams with `cursor` and `limit` (cursor = last entry id and stream; default and maximum `RAG_JOBS_DEAD_LETTER_PAGE_LIMIT`). `GET /v1/knowledge-bases` and the files list use the same helper (`platform/pagination.py`, `meta.page {cursor, limit}`); the KB list defaults to `RAG_KB_PAGE_DEFAULT_LIMIT` (100) so callers that expect every KB keep working. The request span (`rag.http.request`) covers `/v1/*` only (`platform.tracing.is_traced_http_path`).
Successful jobs operations log their affected count; failed requests use the access log's status and request context without an additional success-shaped jobs event.

The application passes `Config.environment` to logging configuration, preserving the `env` log field. Middleware binds only the request ID; handler logs inherit it and the active request span, including synchronous handlers. Logging fields follow the [shared contract](../../../../backend-core/internal/platform/logging/README.md#log-field-contract). `/readyz` checks Postgres, Redis, MinIO and Qdrant with `RAG_READINESS_TIMEOUT_SECONDS` each; failures are logged by name and the 503 body shows only `INTERNAL_ERROR`. `create_app` takes `Resources`; tests pass `tests/support.FakeResources`.

The access log is one `request completed` line per request: method, route (FastAPI pattern or `unmatched`), status, integer `duration_ms`, `request_id`, and `org_id`/`jti` when an App token was accepted (read from `request.state` after the handler). Level: info 2xx/3xx, warning 4xx, error 5xx. The root span gets `org_id`.

The root span `rag.http.request` carries `request_id` and `openinference.span.kind=CHAIN`. Every response, including errors, carries `X-Ragx-Trace-Id` (32 lowercase hex characters) so core can log it on `tool.call` and Grafana can open the trace in Phoenix (`/redirects/traces/<id>`). `org_id` comes from the authenticated caller state, never from parameters. The app uses its own tracer provider; only the serve CLI installs it globally. Phoenix export failures do not block requests.

### KB tools

POST `/v1/tools/kb_search`, `/kb_outline`, `/kb_read_section`, and `/kb_list_documents` require their own `tool:<name>` scope and a `kb` claim. Organization comes only from `oid`, KB only from `kb`; closed bodies reject identity overrides. The manifest advertises closed JSON schemas, the configured `timeoutMs` (default 20000), `failureMode: skip`, and `readOnly: true`, `idempotent: true`, `public: true`. Tool routes in the manifest are relative to the versioned API base. All tool work has the same configured deadline; expiry raises the catalog `DEPENDENCY_TIMEOUT`, which reaches the wire as HTTP 504 with an `INTERNAL_ERROR` body and the `requestId` (5xx bodies are masked, rule 4). Access logs and root spans carry `tool`; tool spans suppress exception content and are marked ERROR only for deadline expiry, unexpected exceptions and 5xx `AppError`s, not for ordinary 4xx answers such as `KB_FILE_NOT_FOUND`. `kb_search` `docTypes` entries and `kb_list_documents` `docType` use one normalisation rule (trimmed, leading dot dropped, lowercased) to the stored form and must be alphanumeric. Embedding and reranking receive the explicit periodic stdout metrics recorder; its provider is shut down with the app.

HTTP RED metrics use `ragx_http_requests_total` and `ragx_http_request_duration_seconds`, with bounded method, route pattern, and status attributes; request and tenant IDs are excluded. The latency histogram uses the second-scale buckets of `JOB_DURATION_BUCKETS_SECONDS` through a view in `configure_worker_metrics`.

## Common failures
- Missing credentials: supply the required RAG_ environment variables.
- Bootstrap connection failure: start MinIO and Qdrant.

`X-Request-Id` is accepted only when it matches the shared pattern. Otherwise the middleware generates a new `req_` id; the rejected value is never logged. Completion logs include monotonic elapsed `duration_ms` and add `request_id_source` for generated ids and `client_request_id_rejected` when a client value was rejected.

KB creation accepts optional `describeImages` (default false); KB responses echo the stored snapshot. The controller passes this setting to the service; org identity still comes only from the signed caller. See `tests/integration/test_ingest_figures.py` for API-to-ingest coverage.


## Organization deletion

orgs.delete_org serves signed DELETE /v1/orgs/{orgId}: 403 for oid/path mismatch, 202 for durable purge acceptance and 404 after completion. Existing HTTP access logs, request IDs and RED metrics cover this boundary.

## Chat attachments (M5)

M5 installs the attachment router and private attachment_search route. All attachment reads/writes require signed conversation scope; copy-to-KB also requires the signed KB. Existing HTTP logging and RED middleware cover these routes.

POST /v1/knowledge-bases/{kb_id}/imports requires kb:write; accepts the Google export descriptor and returns 202 with a normal KbFile.
