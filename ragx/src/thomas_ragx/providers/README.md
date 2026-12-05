# Providers

## Purpose
Provider adapters resolve per-call access and return catalog errors for the ingest and retrieval pipelines.

## Entry points
- `embedding.Embedder` defines the async embedding boundary.
- `embedding.LiteLLMEmbedder` calls `litellm.aembedding` through its module attribute so OpenInference observes requests, and sorts vectors by response index. `embed(model, texts, dimensions=None)` sends `dimensions` only when a KB asked for a reduced size (MRL); `None` leaves the provider call unchanged.
- `litellm_errors.to_app_error` maps authentication, invalid requests, missing models and permission refusals to non-retryable `LLM_PROVIDER_REJECTED`; rate limits, timeouts, outages and other failures become retryable `PROVIDER_UNAVAILABLE` (B19).
- `decision_rerank.DecisionReranker` reranks with a decision model through OpenRouter's alpha Decisions API (`POST /api/alpha/decisions`, the endpoint core reaches with Genkit's System One plugin). One request carries up to `RAG_RERANK_DECISION_BATCH` (30) documents: the state is `{query, documents}`, and each document gets one `noul` (yes/no) question `d<global index>` whose answer is a probability in [0, 1]. The answer set must match the question ids exactly and every probability must be a finite number in range, otherwise `LLM_PROVIDER_REJECTED` without retry. 429, 408 and 5xx are retryable `PROVIDER_UNAVAILABLE` with `Retry-After`; every other status, 402 (out of credits) included, is a refusal. Usage (`input_tokens`, `output_tokens`, `cost`) is recorded for each HTTP call, so the eval can price it. The `transport` constructor argument exists for tests.
- `usage_scope.UsageLedger` / `UsageScope` open the usage sink for one API request or worker job and write what it collected to `provider_usage` when the scope ends (see "Usage ledger" below). `usage_repository` is the SQL (batch insert, report query, org delete, retention delete). `usage_report` parses `--since` and formats `ragx usage report`.
- `openrouter_rerank.rerank` calls OpenRouter's fixed rerank endpoint with the stored provider key. LiteLLM does not dispatch its rerank API to OpenRouter; this adapter is shared by retrieval and the UI model probe.

## Dependencies
Uses registry model handles, LiteLLM, the injected platform retry factory and the ragx Postgres pool (usage ledger). Used by the ingest embedding cache, retrieval, attachments, the worker and the model probes.

## Run & test
```bash
uv run pytest -q tests/unit/test_embedder.py tests/unit/test_litellm_errors.py tests/unit/test_usage_scope.py tests/unit/test_usage_holes.py tests/unit/test_usage_report.py
uv run pytest -q tests/integration/test_usage_repository.py tests/integration/test_usage_scopes.py   # Docker
```

## Conventions
Keys and base URLs are passed on each LiteLLM call; never assign LiteLLM global credentials. OpenRouter rerank sends its key only to the fixed OpenRouter endpoint and never sends `request_id`. Logs contain provider kind, outcome and duration only; request context supplies `request_id`. Outbound RED metrics use only bounded provider kind and outcome labels. Call through the LiteLLM module attribute after process startup installs its instrumentor and content policy.

## Common failures
- Provider rejects access: correct the registry credential or model configuration; rejected calls are not retried.
- Provider unavailable: bounded retries use the injected platform retry policy and honor provider Retry-After headers.

## Configured metrics and response validation
`LiteLLMEmbedder(retrying_factory, metrics=recorder)` requires an injected `EmbeddingRecorder`; worker wiring supplies its configured `WorkerMetrics`. No global meter is used. Each response must contain exactly one index for every input position; duplicate, missing or out-of-range indices raise non-retryable `INGEST_EMBEDDING_MISMATCH`.

## Optional section summaries
`chat.ChatModel` defines completion; `chat.LiteLLMChat(retrying_factory, metrics=recorder)` calls the module-level `litellm.acompletion` with per-call model access, maps provider errors and uses platform retry including Retry-After. Completion logs contain kind, outcome and duration; worker context supplies request_id. No prompts, responses or provider error messages are logged. Inject the configured `WorkerMetrics` recorder when wiring the summarizer in Task 3b-6. Run `uv run pytest -q tests/unit/test_chat.py tests/unit/test_summaries.py`.

## Usage recording
`usage.py` holds a context-local sink: `collect_usage()` opens one, `record_input_only_usage(model, usage, detail)` (embedding and rerank calls, which have no output side), `record_usage(...)`, `record_reported_usage(...)` (for providers that name their counts differently, as the Decisions API does) and `record_vendor_usage(...)` (Datalab, which has no registry model) append what the provider reported (`usage.cost`, token counts; `None` means not reported, never zero). Each record carries a `CallDetail` (operation, outcome, error code, duration, units). Outside an open sink the functions do nothing, so tests and callers without a scope pay nothing, and a record whose `detail.operation` is `None` is priced in memory (the eval) but never persisted. The eval keeps its own bare `collect_usage()`; it never opens a `UsageScope`, so it cannot write to the table.

Every billed call records, including the ones ragx then rejects: the embedding and rerank adapters record in `finally` once a response exists, with `outcome=error` and the catalog `error_code` when validation fails (a call that raised before any response records nothing). LiteLLM's rerank response has no cost, only `meta.tokens.input_tokens` or `meta.billed_units.total_tokens`; a bare `search_units` count is not a token count and is ignored.

## Usage ledger
`UsageLedger.scope(org_id, flow, request_id, kb_id?, file_id?, conversation_id?)` is an async context manager. It opens the sink, and on exit (in `finally`, also when the body raises) converts the collected calls to `UsageRow`s and writes one batch to `provider_usage`. Attribution comes only from signed claims or queue messages (`Caller`, `StreamMessage`), never from a request body. A malformed id becomes NULL. An empty scope makes no database call.
- Flows: `kb_search` (`KbToolService.search`), `attachment_search` (`AttachmentSearch.search`), `ingest` and `attachment_index` (worker `_traced`; an attachment's id fills `file_id`), `probe` (`LiteLLMModelChecker`; org = the signed org on KB create, `platform` for `/ui`). Purge streams open no scope. Never open a scope inside `SearchService`: the eval calls it under its own sink.
- Cost source: provider-reported `usage.cost` (`provider`), else registry price x tokens (`price_table`; an input-only call needs only the input price, a call with output tokens needs both), else `unknown` with `cost_usd` NULL. A response with no usage still writes a row.
- A flush failure (or `RAG_USAGE_FLUSH_TIMEOUT_SECONDS`) logs `provider usage flush failed` once with `request_id`, `count`, `error_type`, `duration_ms`, counts `rag_provider_usage_flush_total{outcome=error}` and is swallowed; the write is shielded so a cancelled request still records spend. It never fails the request or the job, and never masks the handler's exception (retry and DLQ depend on it).
- Metrics (no org, KB, model or request labels): `rag_provider_usage_records_total{operation,cost_source}`, `rag_provider_cost_usd_total{operation,provider_kind}` (known cost only), `rag_provider_usage_flush_total{outcome}`.
- Retention: the sweeper deletes rows older than `usage_retention_days` (90). Org purge deletes the org's rows; KB and file purge keep them.
- Report: `ragx usage report --since 1h|7d|<ISO date> [--until <ISO>] [--org <id>] [--json]`, read-only, grouped by operation, provider kind, model and cost source. Every group and the TOTAL line print `known_cost_usd`, `rows` and `unknown_rows`; there is never a total without the unknown count. Run it in the container: `docker compose -f deploy/ragx/docker-compose.yml exec ragx-api ragx usage report --since 1h`.
