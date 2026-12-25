# Retrieval

## Purpose
Vietnamese segmentation (S6/B11), offline BM25 encoding (B12), and tenant scoped Qdrant persistence (B1–B4).

## Entry points
`manifest_document(timeout_ms, version)` publishes the first-party App contract (`schemaVersion: 1`,
`id`/`name`: `ragx`, distribution version, no `service` block). Tools stay in core's prompt-cache order:
`kb_search`, `kb_read_section`, `kb_outline`, `kb_list_documents`. Each advertises a closed input schema,
`/tools/<name>` route relative to the versioned API base, `failureMode: skip`, and `readOnly`, `idempotent`,
and `public` set to true. Timeouts must be within the contract's inclusive 100–30000 ms range.

The input schemas are the compact form the model reads (`compact_input_schema`): pydantic's `$defs`/`$ref`, `title`, `default: null` and `anyOf [X, null]` are folded away, so each equals its component in `contracts/openapi/ragx.v1.yaml` (`tests/unit/test_manifest_openapi.py`). The tool descriptions are the text core's embedded fallback also carries; the manifest is their one source, so change both in one commit. `KbListDocumentsInput.limit` is bounded 1–100 by the contract (`LIST_LIMIT_MIN`/`LIST_LIMIT_MAX`), and a docType carries its description; `KbSearchInput` has no docstring because pydantic would publish it to the model.

`Segmenter.segment` applies the same tokenizer to passages and queries. `create_segmenter` accepts `underthesea` or `none`. `SparseEncoder` lazily constructs FastEmbed BM25 from an empty local directory, without stemming or downloads; Qdrant applies IDF. Call synchronous encoding through `asyncio.to_thread`.

`QdrantStore` ensures one dense cosine and BM25 collection per embedding model and dimension, with keyword tenant indexes on `org_id` and `kb_id` and a file index. Replacing a file deletes its old points before batched upserts to avoid orphans.

## Tenancy and payload
`tenant_filter(org_id, kb_id, ...)` is the single filter entry point; both values are required on reads and deletes. Payloads contain org, KB, file, version, chunk identity/index, node, section, pages, block IDs and locator offsets, document type/name, language, clean text, and creation timestamp. Point IDs are deterministic UUIDv5 values derived from chunk IDs.

## Configuration and verification
Typed config supplies tokenizer, BM25 k/b/average length, Qdrant timeout and upsert batch size. Unit tests block sockets during BM25 construction; integration tests exercise collection idempotence, replacement, tenant isolation and locator payloads against Qdrant 1.19.1.

Indexed points carry org_id, kb_id, file_id, version, chunk_id/index, node_id, section, page_start/end, block offsets and locators, doc_type, file_name, lang, text and created_at. Dense and BM25 vectors share a deterministic UUIDv5 point id.


## Hybrid search
`SearchService.search(org_id, kb, query, filters)` embeds with the KB's stored embedding model (asking for `kb.embedding_dimensions_requested` when the KB uses a reduced size, so the query sits in the same vector space as its passages),
encodes the query with the same BM25 segmenter as ingest, and calls `QdrantStore.hybrid_query`.
Dense and sparse prefetches (40 each) and the final RRF query all carry `tenant_filter(org_id, kb.id, ...)`.
Optional file IDs and document types only narrow that filter. A missing collection returns no candidates.
The 30 fused candidates are checked in Postgres before reranking: only non-deleted files in the org
with `ready` or `degraded` status remain, excluding superseded files pending purge (C3).

Role `rerank` takes a model with the `rerank` or the `decision` capability (M6 measure 3). `rerank_router.RoutingReranker`
sends it to the provider reranker (`LiteLLMReranker`) or to `providers.decision_rerank.DecisionReranker` by `rerank_kind`
(`rerank` wins when a model has both). A model with neither raises `LLM_MODEL_CAPABILITY_MISMATCH`.
Scores below the floor of the kind are removed: `RAG_SEARCH_MIN_RERANK_SCORE` (0.1) for provider relevance scores,
`RAG_RERANK_MIN_SCORE_DECISION` (0.5) for decision probabilities, because the scales differ. At most
`RAG_SEARCH_RESULT_LIMIT` (8) results remain. An empty answer sets `insufficient_evidence=true` (C4).

**Fused-order fallback.** Search returns the fused (RRF) order, first `RAG_SEARCH_RESULT_LIMIT` candidates and no floor,
when `RAG_RERANK_ENABLED=false`, when role `rerank` has no model (reason `role_not_assigned`), or when the reranker fails
with a retryable error (reason `rerank_failed`; the retries of the platform policy ran first). Each degraded search logs
one `rerank fallback` warning (`reason`, `error_code`, request id from the context) and sets the span attribute
`retrieval.rerank_fallback=true` on `rag.retrieval.search`. A refusal (`LLM_PROVIDER_REJECTED`: bad key, no credits,
bad request) is never turned into a fallback, because that would hide a broken setup. With no floor, a question the
KB cannot answer still gets evidence, so the answer can sound sure when it should not: the eval reports
`noEvidenceRate` for the fallback. The score of a fused result is its RRF score, not a relevance score.
Core owns corrective query rewriting; callers use `node_id` to request sections.

Citation labels are `[n.k]`, numbering results and their blocks from 1. Each block carries its
`block_id`, exact chunk text sliced by stored offsets, and stored locator (C6).
Spans `rag.retrieval.search` and `rag.retrieval.rerank` use OpenInference `RETRIEVER` and `RERANKER`.
Candidate/result counts are safe attributes; `input.value` contains the query only with
`RAG_TRACE_CONTENT=true`. Document content is never attached by these spans (C12).

`LiteLLMReranker(retrying_factory, metrics=recorder, timeout_seconds=...)` passes credentials per call, maps provider errors,
and uses platform retries including `Retry-After`. The required recorder implements
`observe_rerank_call(kind, outcome, duration_seconds)`; `WorkerMetrics` provides it through an injected
meter. Completion logs include request ID, duration and bounded outcome without query, documents,
credentials or provider exception text. API tool assembly must pass its configured exported recorder.
OpenRouter rerank calls its fixed `/api/v1/rerank` endpoint directly because LiteLLM's rerank dispatcher
does not route OpenRouter. The adapter sends the stored provider key only to OpenRouter and validates
the same index and score contract as other providers. Other rerank providers still use LiteLLM.

`create_search_service(config, resources, registry, tracer, metrics)` in `factory.py` is the single production construction of `SearchService`, used by the API and `ragx eval run`. It passes the configured `WorkerMetrics` recorder to the embedder and the reranker, so each entry point exports provider RED metrics. `BM25_DIR_NAME` lives there and ingest imports it, so queries and ingest share one BM25 directory.

Run `uv run pytest -q tests/integration/test_search.py tests/unit/test_rerank.py` from `ragx/`.
Missing rerank roles require an operator role assignment; deleted-file points are harmless while purge waits.


Rerank responses must contain unique integer indices within the input document bounds and finite numeric
scores. Booleans, coerced strings/fractional indices, duplicates and malformed result rows are rejected
as `LLM_PROVIDER_REJECTED` without retry or provider content in errors/logs. Search spans record ERROR
status without exception text, traceback events or status descriptions, so dependency errors cannot
export query/document/credential content through those fields.

The four KB tools use closed camelCase DTOs and `KbToolService`; the repository scopes every lookup and recursive step by org and KB. Outline and section reads require live ready/degraded files. Lists include confirmed statuses and use the shared file cursor encoding. Tool spans have bounded deadlines and suppress exception details.

`kb_list_documents.docType` and `kb_search.filters.docTypes` use the same `StoredDocType` validator: trim whitespace, remove the leading dot, lower-case, then require an alphanumeric extension. The list service receives the stored form and matches the file-name suffix.

`read_section` fetches the section in pages of `section_page_rows` blocks (keyset on `position`, `tool_repository.section_blocks`) and stops as soon as the character cap is reached, so it reads at most one page past the cap however long the section is (Codex I2). Section output preserves whole blocks where possible. An oversized first block is clipped to `section_max_chars` and marked `truncated`, so the configured character bound holds even for a single large block.

`kb_search` results carry `fileVersion` (the point's stored `version`), so clients can tell a reingested file's blocks apart.

`rag.retrieval.search` has child spans `rag.retrieval.sparse_encode` and `rag.retrieval.hybrid_query` (the Qdrant query), so the step has no untraced gap; like the others they carry no query text. ragx logs `duration_ms` as whole milliseconds.

## Dependencies

- Uses: registry model handles, providers, Postgres KB/file metadata, Qdrant, FastEmbed BM25, tokenizer and injected tracing/metrics.
- Used by: API KB tools, ingest indexing and the ragx evaluation runner.

## Run & test

```bash
cd ragx
uv run ruff check src/thomas_ragx/retrieval
uv run mypy src
uv run pytest -q tests/unit/test_rerank.py tests/unit/test_tool_service.py tests/unit/test_search_factory.py
# Docker-backed retrieval checks:
uv run pytest -q tests/integration/test_search.py
```


QdrantStore.delete_org_points is the organization-deletion administrative filter: exact org_id across every collection, including orphaned points whose KB row no longer exists. Ordinary retrieval and KB/file deletion still require both org and KB filters. Other org points/collections remain intact.

## Chat attachments (M5)

M5 appends private tool `attachment_search` (`public: false`) to the existing tool order. `conversation_filter` requires org and conversation, and Qdrant creates the conversation keyword index when the first attachment is indexed; KB-only collection setup performs its original calls. Attachment points deliberately omit kb_id; KB filters cannot match them. Conversation retrieval checks live ready unexpired rows and shares KB reranking thresholds and fallbacks under `rag.attachment.search`.

Attachment vector spaces are pinned by embedding_model_id and embedding_dims at successful indexing. Search embeds once per distinct conversation pin and merges candidates before the shared rerank policy. Role changes affect new attachments only. Deletion locks and rereads the row and removes points across all collections regardless of mode, including failed partial writes. Deploy migration 0014 before changing the embedding role: legacy indexed rows are backfilled from that role; if it was already changed, restore the original role for migration or reindex those legacy rows. Keep pinned models/providers available for the attachment lifetime.
