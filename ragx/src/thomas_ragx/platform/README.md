# RAG platform

## Purpose
Owns typed config, catalog errors, safe structured logging, tracing, and retry helpers.

## Entry points
- `config.py`, `config.yaml`: typed configuration and non-secret defaults.
- `constants.py`: shared HTTP status thresholds used by responses and retries, and the `OUTCOME_SUCCESS` / `OUTCOME_ERROR` values of provider-call logs, metrics and ledger rows.
- `errors.py`: AppError, language selection and the `field_error` / `fields_error` builders for `details.fields`.
- `error_codes_gen.py`: shared definitions covering authentication, internal service-token validation, and provider/model registry errors.
- `http_response.py`: success_body, error_response, request_id_of, and exception handlers; error bodies carry `requestId`.
- `request_id.py`: shared request id header, pattern and prefixes (mirrored from `contracts/request-id.json`, checked by `test_request_id.py`), `is_valid_request_id`, `accept_request_id`, and `new_job_id` (the `job_` id for work with no inbound request: worker jobs, sweeps, CLI replays).
- `request_state.py`: request.state names shared by auth and the access log.
- `logging.py`, `retry.py`: shared logging and retry infrastructure; `retry.backoff_seconds` is the full-jitter delay for callers that sleep between requeues themselves (the stream consumer).
- `timing.py`: `MILLISECONDS_PER_SECOND` and `elapsed_ms(started)`, the one way to compute a `duration_ms` log field from a `perf_counter()` reading; `UTC_OFFSET_SUFFIX` and `UTC_SUFFIX` provide shared UTC ISO timestamp suffixes, including the `Z` form used by jobs API and dead-letter timestamps.
- `tracing.py`: tracer provider exporting to Phoenix (`RAG_OTLP_ENDPOINT` + `/v1/traces`, bearer `RAG_PHOENIX_API_KEY`, project `RAG_PHOENIX_PROJECT`), `install_global_tracer_provider` (CLI only), and `apply_trace_content_policy` (`RAG_TRACE_CONTENT`, default off).

## Dependencies
- Uses: generated catalog, pydantic-settings, structlog, and OpenTelemetry.
- Used by: API, CLI, bootstrap, and tests.

## Run & test
```bash
task gen
cd ragx
uv run mypy src
uv run pytest -q tests/unit
```

## Conventions
See the [RAG service conventions](../../../README.md#conventions) for Config, credentials, shared naming, and boundary logging. Generated error_codes_gen.py is owned by task gen.

Config uses `environment`, `retry_base_delay_seconds`, and `retry_max_delay_seconds` in Python. Explicit validation aliases preserve `RAG_ENV`, `RAG_RETRY_BASE_DELAY_S`, and `RAG_RETRY_MAX_DELAY_S`; aliases contain the complete variable name because pydantic-settings does not apply `env_prefix` to them. Name validation also allows callers to construct Config with these Python field names, with constructor values taking precedence over environment values. Non-secret defaults live in `config.yaml`.

Presigned URLs use four settings: `RAG_S3_PUBLIC_ENDPOINT` (the origin browsers reach MinIO at, a full `http(s)://host[:port]` URL with no path; dev `http://localhost:9000`), `RAG_S3_REGION` (default `us-east-1`), `RAG_UPLOAD_URL_TTL` (YAML `900` seconds) and `RAG_DOWNLOAD_URL_TTL` (YAML `60`). TTLs are `timedelta` fields between 1 second and 7 days: YAML holds whole seconds, and environment overrides are ISO 8601 durations (`PT15M`, `PT60S`); a bare `"30"` is rejected.

Configuration precedence is constructor > process environment > `.env` > `config.yaml`. `load_config` can read a different dotenv path through `RAG_ENV_FILE`. Compose passes `deploy/ragx/.env` through `env_file` and derives only network endpoints and the MinIO/Phoenix credentials shared with other containers. The environment and dotenv sources disable field-name validation so renamed Python attributes cannot create unplanned environment spellings.

`RAG_HTTP_KEEP_ALIVE_SECONDS` is a positive integer (default 75) passed to Uvicorn's `timeout_keep_alive`. It must be greater than core's `CORE_RAGX_IDLE_CONN_TIMEOUT` (default 60 seconds), so core retires an idle connection first.

RAG pipeline settings (M1.3, defaults in `config.yaml`):
- `RAG_UPLOAD_MAX_BYTES` is 52428800 (50 MB since 2026-10-11); `contracts/kb-upload.json` `maxFileBytes` must equal it.
- `RAG_EVAL_FETCH_MAX_BYTES` (52428800) caps one document downloaded by `ragx eval golden fetch`.
- `RAG_EVAL_FETCH_TIMEOUT_SECONDS` (60.0) limits each golden document HTTP request.
- `RAG_EVAL_FETCH_USER_AGENT` identifies golden corpus downloads and links to the project repository for contact.
- `RAG_EVAL_MAX_SETUP_USD` (1.0) is the ragx share of the M6 setup budget: `ragx eval golden generate` refuses when its estimate exceeds it. `RAG_EVAL_GENERATION_INPUT_TOKENS_PER_DOC` (30000) and `RAG_EVAL_GENERATION_OUTPUT_TOKENS_PER_DOC` (6000) are the estimator inputs and also cap one generation call (4 characters per token of input, the output as `max_tokens`). `RAG_EVAL_ITEMS_PER_DOC` (8) sets the per-document question quota, `RAG_EVAL_FIGURE_ITEMS_TARGET` (16) the figure pages offered to the vision model, `RAG_EVAL_FIGURE_QUESTIONS_PER_PAGE` (1) the questions asked per planned figure page (`--figure-questions-per-page` overrides it), `RAG_EVAL_FIGURE_MIN_AREA_RATIO` (0.02) the smallest picture share of a page that counts as a figure, `RAG_EVAL_FIGURE_CLUSTER_TOLERANCE` (3.0 points) how close vector drawings must be to form one chart cluster, `RAG_EVAL_FIGURE_REGION_PADDING` (20.0 points) the margin added around a chart cluster so its axis labels count as chart text (R-8j), and `RAG_EVAL_FIGURE_RENDER_ZOOM` (2.0) the PNG render scale.
- `RAG_EVAL_MIN_SLICE_ITEMS` (10) is the smallest number of applicable ids a slice needs before `ragx eval compare` gates it; smaller `(slice, metric)` pairs are skipped and listed under `skippedSlices`. `RAG_EVAL_BOOTSTRAP_SAMPLES` (1000) and `RAG_EVAL_BOOTSTRAP_SEED` (20261028) fix the paired bootstrap, so one pair of reports always gets one verdict. `RAG_EVAL_PHOENIX_URL` (`http://phoenix:6006`) is where `ragx eval publish` and `ragx eval run --measures` reach Phoenix; `RAG_PHOENIX_API_KEY`, when set, is sent as a bearer token.
- `RAG_INGEST_CONCURRENCY` (2, at least 1) is the number of sequential ingest consumers per worker.
- `RAG_INGEST_VISIBILITY_TIMEOUT_MILLISECONDS` (1800000) is the ingest stream's reclaim time and the file lease length. `Config` rejects a value at or below `2 x RAG_DATALAB_TIMEOUT_SECONDS x 1000 + RAG_STREAM_VISIBILITY_TIMEOUT_MILLISECONDS`: a healthy slow convert (and its quality retry) must never be reclaimed and run twice (ruling A11). `Config.ingest_job_deadline_seconds` (derived, not a setting) is this value minus `RAG_STREAM_VISIBILITY_TIMEOUT_MILLISECONDS`, in seconds: the end-to-end deadline of one ingest attempt, so an attempt ends before its lease expires (Codex I1). `Config.ingest_lease_seconds` (derived) is the visibility timeout minus half the stream visibility timeout: the DB lease ends half a margin after the deadline and half a margin before Redis may reclaim (m3). `Config.ingest_recovery_grace_seconds` (derived) is the stream visibility timeout: how long past its lease a stalled in-progress file waits before the worker sweep re-drives it.
- `RAG_WORKER_HEARTBEAT_INTERVAL_SECONDS` (10.0), `RAG_SWEEP_INTERVAL_SECONDS` (600.0), `RAG_UPLOAD_SWEEP_GRACE_SECONDS` (300, added to `RAG_UPLOAD_URL_TTL` for the sweep cutoff) and `RAG_WORK_DIR` (`/tmp/ragx-work`, temp copies of raw files).
- Datalab: `RAG_DATALAB_API_KEY` is optional and secret (`.env` only); without it ingest parses locally and marks files `degraded`. `RAG_OCR_BASE_URL`, `RAG_DATALAB_MODE` (`balanced`), `RAG_DATALAB_RETRY_MODE` (`accurate`), `RAG_DATALAB_MIN_QUALITY` (3.0), `RAG_DATALAB_TIMEOUT_SECONDS` (600.0), `RAG_DATALAB_POLL_INTERVAL_SECONDS` (2) and `RAG_DATALAB_SKIP_CACHE` (false = the SDK default: Datalab's result cache stays on; the SDK still sends `skip_cache=false` explicitly, since it sends every non-None option). `RAG_LOCAL_FIRST_EXTENSIONS` (a list, default `[.docx, .pptx]`, owner decision O6) names the extensions parsed locally first, with Datalab as the rescue when the local parse fails or yields no blocks; entries are lower-cased and must start with a dot. A blank `RAG_DATALAB_API_KEY` counts as no key, and `RAG_DATALAB_POLL_INTERVAL_SECONDS` must be greater than 0 and at most `RAG_DATALAB_TIMEOUT_SECONDS` (the SDK's `max_polls` is the timeout divided by it; 0 polls would submit and bill a job that is never read). Ragx never reads the SDK's own `DATALAB_*` variables.

`RAG_REDIS_SOCKET_TIMEOUT_SECONDS` (`redis_socket_timeout_seconds`, default 15.0, must be positive) is the read timeout of every ragx Redis client (`resources.create_redis`). redis-py applies it to blocking reads, so `Config` rejects a value at or below `RAG_STREAM_BLOCK_MILLISECONDS` / 1000 (default 5): otherwise each idle `XREADGROUP BLOCK` raises `TimeoutError` (redis-py defaults to 5 s) and the worker logs `stream poll failed` every cycle. Keep it well above the block (the default is 3x): `Config` only checks `>`, so 5.01 s passes yet times out under any network delay. It still bounds a dead connection.

Model registry and admin UI settings (defaults in `config.yaml`): `RAG_MODEL_LISTING_TIMEOUT_SECONDS` (30.0) bounds OpenRouter's two list calls during Sync; `RAG_MODEL_PROBE_TIMEOUT_SECONDS` (30.0) bounds each Test call and the embedding-size probe; `RAG_UI_MODELS_PAGE_SIZE` (50) is the number of rows on one page of the Models list. All must be positive.
`RAG_JOBS_DEAD_LETTER_PAGE_LIMIT` (`jobs_dead_letter_page_limit`, default 100) is the default and maximum dead-letter page size and must be positive. `RAG_KB_PAGE_DEFAULT_LIMIT` (`kb_page_default_limit`, default 100) is the KB list default page size (maximum `RAG_PAGE_MAX_LIMIT`). `pagination.py` is the one cursor contract: `page_params` (limit validation, `OUT_OF_RANGE`), `split_page` (limit+1 fetch), opaque base64url keyset cursors (`INVALID` on garbage).

`HTTP_STATUS_CLIENT_ERROR`, `HTTP_STATUS_RATE_LIMITED` and `HTTP_STATUS_SERVER_ERROR` in `constants.py` provide the shared logging, retry and HTTP response thresholds.

Logging recursively copies and redacts dictionaries, lists, and tuples, including secret ancestor keys and bearer/sk values. Usage fields such as input_tokens remain visible, and input containers are not mutated.

`configure_logging(level, service, environment)` binds the configured service and environment once in contextvars. Request middleware adds request context, and active spans supply correlation. See the shared [log field contract](../../../../backend-core/internal/platform/logging/README.md#log-field-contract).

Each app owns its tracer provider; the factory never installs a global provider. The serve CLI installs it for future OpenInference instrumentors and shuts it down after uvicorn exits, flushing pending exports. Both CLI commands set `OPENINFERENCE_HIDE_INPUTS` and `OPENINFERENCE_HIDE_OUTPUTS` from `RAG_TRACE_CONTENT`, overriding stale environment values so prompts and responses remain hidden by default. Phoenix credentials use `SecretStr` and are sent only in the exporter's authorization header.

When tracing is configured, Phoenix keys containing whitespace, control characters, or non-ASCII text fail with the catalog `VALIDATION_FAILED` error before a provider or exporter is built. This prevents HTTP header validation exceptions from leaking credentials through the exporter's standard-library logger. Missing, empty, or ordinary incorrect keys still allow startup; Phoenix rejects their exports while the API keeps serving.

## Common failures
- Missing credentials: supply the required RAG_ environment variables.
- Bootstrap connection failure: start MinIO and Qdrant.

Chunking uses `RAG_CHUNK_TARGET_WORDS` (350), `RAG_CHUNK_MAX_WORDS` (700), and `RAG_CHUNK_OVERLAP_WORDS` (50). Counts are whitespace tokens. Config requires non-negative overlap, positive target and maximum, and overlap < target <= maximum.

## LiteLLM instrumentation
`instrument_litellm(provider)` installs OpenInference wrappers for LiteLLM module calls. API and worker entry points call it after installing their tracer provider and applying `RAG_TRACE_CONTENT`; inputs and outputs stay hidden by default.

`AppError.retry_after` keeps only the provider Retry-After header, separate from public response details. The retry policy honors it after SDK errors are mapped. A content-aware OpenInference config omits input/output values and embedding text/vectors when hidden; the pinned upstream mask alone leaves embedding text visible.

LiteLLM setup installs a span processor that replaces each new SDK span's public exception/status recording methods before provider calls run. Only exception class and error status survive; raw provider messages, stack traces, supplied exception attributes and status descriptions are discarded before any exporter sees the span. This policy always protects provider secrets, including when content tracing is enabled.

Retrieval config: `RAG_VI_TOKENIZER` selects `underthesea` (default) or `none`; `RAG_BM25_K`, `RAG_BM25_B`, and `RAG_BM25_AVG_LEN` default to 1.2, 0.75, and 256.0. `RAG_QDRANT_UPSERT_BATCH_SIZE` defaults to 128 and `RAG_QDRANT_TIMEOUT_SECONDS` to 30. Positive sizes/timeouts/average length and BM25 b in [0, 1] are validated.

Optional summaries use `RAG_NODE_SUMMARIES_ENABLED` (true), `RAG_NODE_SUMMARY_MAX_NODES` (200), `RAG_NODE_SUMMARY_INPUT_CHARS` (4000), and `RAG_NODE_SUMMARY_MAX_TOKENS` (120). Counts and limits must be positive; YAML supplies defaults and normal constructor/environment/dotenv precedence applies. Missing chat.fast disables summaries for that ingest without failing the file.

`RAG_EMBEDDING_BATCH_SIZE` (`embedding_batch_size` in config.yaml, default 100) bounds provider embedding batches and must be positive.

`RAG_EMBEDDING_DIMS_OVERRIDE_ENABLED` (`embedding_dims_override_enabled`, default `false`) lets `POST /v1/knowledge-bases` honour `embeddingDimensions` (MRL, a smaller vector per chunk). Off ignores the field. Turn it on only for a model that supports `dimensions`; KB create probes it and refuses a model that does not. The M6 6.3-4 check verified the code path, not retrieval quality, so the default stays off.


## Search settings
Hybrid retrieval defaults live in `config.yaml`: `RAG_SEARCH_DENSE_LIMIT=40`,
`RAG_SEARCH_SPARSE_LIMIT=40`, `RAG_SEARCH_FUSED_LIMIT=30`, `RAG_SEARCH_RESULT_LIMIT=8`,
and `RAG_SEARCH_MIN_RERANK_SCORE=0.1`. Limits must be positive and the score floor is in [0, 1].
Rerank (M6 measure 3): `RAG_RERANK_ENABLED=true` (false returns the fused order with no floor), `RAG_RERANK_MIN_SCORE_DECISION=0.5` (floor for decision-model probabilities, in [0, 1]) and `RAG_RERANK_DECISION_BATCH=30` (documents per decision request, positive).
Normal constructor > process environment > dotenv > YAML precedence applies.
Tracing also exports `SPAN_KIND_RETRIEVER`, `SPAN_KIND_RERANKER`, `SPAN_KIND_TOOL` and
`ATTR_INPUT_VALUE`; retrieval query attributes follow `RAG_TRACE_CONTENT`.

KB tools use typed YAML defaults `tool_timeout_ms: 20000`, `section_max_chars: 8000`, `section_page_rows: 64` (blocks fetched per page by `kb_read_section`), and `outline_max_nodes: 500`, each strictly positive (`tool_timeout_ms` must also stay within the App contract's 100–30000 ms, because the manifest publishes it); the corresponding environment overrides use the `RAG_` prefix. `STATE_TOOL` carries the tool name for request logging and root traces.


## Organization deletion

ORG_NOT_DELETABLE and ORG_DELETING come from the shared generated catalog; no Python-local error definitions are added for org deletion.


## Organization restore window (2026-11-14)

Generated error catalog includes the core organization restore conflict/name codes; ragx purge semantics are unchanged.

## Chat attachments (M5)

M5 adds typed attachment limits, inline token threshold, character ratio, image byte limit and TTL defaults in config.yaml. TTL is the ISO 8601 duration PT744H (31 days).

Import defaults: import_allowed_hosts=[www.googleapis.com], import_timeout_seconds=60, overridden by RAG_IMPORT_ALLOWED_HOSTS/RAG_IMPORT_TIMEOUT_SECONDS.
