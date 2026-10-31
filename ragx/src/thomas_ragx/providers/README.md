# Providers

## Purpose
Provider adapters resolve per-call access and return catalog errors for the ingest and retrieval pipelines.

## Entry points
- `embedding.Embedder` defines the async embedding boundary.
- `embedding.LiteLLMEmbedder` calls `litellm.aembedding` through its module attribute so OpenInference observes requests, and sorts vectors by response index. `embed(model, texts, dimensions=None)` sends `dimensions` only when a KB asked for a reduced size (MRL); `None` leaves the provider call unchanged.
- `litellm_errors.to_app_error` maps authentication, invalid requests, missing models and permission refusals to non-retryable `LLM_PROVIDER_REJECTED`; rate limits, timeouts, outages and other failures become retryable `PROVIDER_UNAVAILABLE` (B19).
- `decision_rerank.DecisionReranker` reranks with a decision model through OpenRouter's alpha Decisions API (`POST /api/alpha/decisions`, the endpoint core reaches with Genkit's System One plugin). One request carries up to `RAG_RERANK_DECISION_BATCH` (30) documents: the state is `{query, documents}`, and each document gets one `noul` (yes/no) question `d<global index>` whose answer is a probability in [0, 1]. The answer set must match the question ids exactly and every probability must be a finite number in range, otherwise `LLM_PROVIDER_REJECTED` without retry. 429, 408 and 5xx are retryable `PROVIDER_UNAVAILABLE` with `Retry-After`; every other status, 402 (out of credits) included, is a refusal. Usage (`input_tokens`, `output_tokens`, `cost`) is recorded for each HTTP call, so the eval can price it. The `transport` constructor argument exists for tests.
- `openrouter_rerank.rerank` calls OpenRouter's fixed rerank endpoint with the stored provider key. LiteLLM does not dispatch its rerank API to OpenRouter; this adapter is shared by retrieval and the UI model probe.

## Dependencies
Uses registry model handles, LiteLLM and the injected platform retry factory. Used by the ingest embedding cache.

## Run & test
```bash
uv run pytest -q tests/unit/test_embedder.py tests/unit/test_litellm_errors.py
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

## Usage reporting for the eval
`usage.py` holds a context-local sink: `collect_usage()` opens one, `record_input_only_usage(model, usage)` (embedding and rerank calls, which have no output side) and `record_usage(...)` and `record_reported_usage(...)` (for providers that name their counts differently, as the Decisions API does) append what the provider reported (`usage.cost`, token counts; `None` means not reported, never zero). Outside a `collect_usage()` scope they do nothing, so the API pays nothing. `LiteLLMEmbedder` and the OpenRouter rerank path report; LiteLLM's own rerank response has no usage we read, so it reports all `None` and the eval treats those calls as unpriced.
