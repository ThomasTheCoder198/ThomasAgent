import asyncio
from collections.abc import Iterator, Sequence
from contextlib import contextmanager
from dataclasses import dataclass
from typing import Any, Final, Protocol
from uuid import UUID

import structlog
from opentelemetry.trace import Span, StatusCode, Tracer
from opentelemetry.util.types import Attributes
from qdrant_client.models import ScoredPoint

from thomas_ragx.db.pool import Pool
from thomas_ragx.kb.model import KnowledgeBase, collection_name_for
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.tracing import (
    ATTR_INPUT_VALUE,
    ATTR_SPAN_KIND,
    SPAN_KIND_CHAIN,
    SPAN_KIND_RERANKER,
    SPAN_KIND_RETRIEVER,
)
from thomas_ragx.providers.embedding import Embedder
from thomas_ragx.registry.model import Capability, ModelHandle, Role
from thomas_ragx.retrieval.qdrant_store import (
    FIELD_FILE,
    FIELD_VERSION,
    QdrantStore,
    any_condition,
    conversation_filter,
    tenant_filter,
)
from thomas_ragx.retrieval.rerank import Reranker
from thomas_ragx.retrieval.rerank_router import RerankKind, rerank_kind
from thomas_ragx.retrieval.sparse import SparseEncoder

FIELD_DOC_TYPE: Final = "doc_type"
LABEL_FORMAT: Final = "[{source}.{block}]"
SEARCHABLE_STATUSES: Final = ["ready", "degraded"]
ATTR_CANDIDATES: Final = "retrieval.candidates"
ATTR_RESULTS: Final = "retrieval.results"
ATTR_RERANK_FALLBACK: Final = "retrieval.rerank_fallback"
FALLBACK_ROLE_NOT_ASSIGNED: Final = "role_not_assigned"
FALLBACK_RERANK_FAILED: Final = "rerank_failed"
log = structlog.get_logger(__name__)


class ModelSource(Protocol):
    async def model_handle(self, model_id: UUID) -> ModelHandle: ...
    async def role_handle(self, role: Role) -> ModelHandle: ...


@dataclass(frozen=True)
class SearchFilters:
    file_ids: tuple[UUID, ...] = ()
    doc_types: tuple[str, ...] = ()


@dataclass(frozen=True)
class LabelledBlock:
    label: str
    block_id: str
    text: str
    locator: dict[str, Any]


@dataclass(frozen=True)
class SearchResult:
    source: int
    chunk_id: str
    file_id: UUID
    file_name: str
    file_version: int
    node_id: UUID
    section: tuple[str, ...]
    page_start: int | None
    page_end: int | None
    score: float
    blocks: tuple[LabelledBlock, ...]


@dataclass(frozen=True)
class SearchAnswer:
    results: list[SearchResult]
    insufficient_evidence: bool


def _result(source: int, point: ScoredPoint, score: float) -> SearchResult:
    payload = point.payload or {}
    text = str(payload["text"])
    blocks = tuple(
        LabelledBlock(
            LABEL_FORMAT.format(source=source, block=k),
            str(b["block_id"]),
            text[int(b["char_start"]) : int(b["char_end"])],
            dict(b["locator"]),
        )
        for k, b in enumerate(payload["blocks"], start=1)
    )
    return SearchResult(
        source=source,
        chunk_id=str(payload["chunk_id"]),
        file_id=UUID(str(payload["file_id"])),
        file_name=str(payload["file_name"]),
        file_version=int(payload[FIELD_VERSION]),
        node_id=UUID(str(payload["node_id"])),
        section=tuple(payload.get("section") or ()),
        page_start=payload.get("page_start"),
        page_end=payload.get("page_end"),
        score=score,
        blocks=blocks,
    )


@contextmanager
def _safe_span(tracer: Tracer, name: str, attributes: Attributes) -> Iterator[Span]:
    # Dependencies may echo content in exception messages and tracebacks, even with content tracing off.
    with tracer.start_as_current_span(
        name, attributes=attributes, record_exception=False, set_status_on_exception=False
    ) as span:
        try:
            yield span
        except Exception:
            span.set_status(StatusCode.ERROR)
            raise


class SearchService:
    """Hybrid retrieval with rerank (fused order when off or down), live-file checks and labelled evidence."""

    def __init__(
        self,
        pool: Pool,
        models: ModelSource,
        embedder: Embedder,
        sparse: SparseEncoder,
        store: QdrantStore,
        reranker: Reranker,
        tracer: Tracer,
        *,
        dense_limit: int,
        sparse_limit: int,
        fused_limit: int,
        result_limit: int,
        min_score: float,
        min_score_decision: float,
        rerank_enabled: bool,
        trace_content: bool,
    ) -> None:
        self._pool = pool
        self._models = models
        self._embedder = embedder
        self._sparse = sparse
        self._store = store
        self._reranker = reranker
        self._tracer = tracer
        self._dense_limit = dense_limit
        self._sparse_limit = sparse_limit
        self._fused_limit = fused_limit
        self._result_limit = result_limit
        self._min_score = min_score
        self._min_score_decision = min_score_decision
        self._rerank_enabled = rerank_enabled
        self._trace_content = trace_content

    async def _rerank_model(self) -> ModelHandle | None:
        """None when no model is assigned: search then degrades to the fused order instead of failing."""
        try:
            model = await self._models.role_handle(Role.RERANK)
        except AppError as exc:
            if exc.code is not ErrorCode.LLM_ROLE_NOT_ASSIGNED:
                raise
            return None
        if not {Capability.RERANK, Capability.DECISION} & model.record.capabilities:
            raise AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)
        return model

    async def _embed_query(self, model: ModelHandle, query: str, dimensions: int | None) -> list[list[float]]:
        """The query must be in the KB's vector space, so it asks for the KB's reduced size (None: native)."""
        if dimensions is None:
            return await self._embedder.embed(model, [query])
        return await self._embedder.embed(model, [query], dimensions=dimensions)

    async def _live(self, org_id: str, points: list[ScoredPoint]) -> list[ScoredPoint]:
        ids = list({str((p.payload or {})["file_id"]) for p in points})
        if not ids:
            return []
        async with self._pool.connection() as conn:
            rows = await (
                await conn.execute(
                    b"SELECT id FROM kb_files WHERE org_id = %s AND id = ANY(%s) AND deleted_at IS NULL "
                    b"AND status = ANY(%s)",
                    (org_id, ids, SEARCHABLE_STATUSES),
                )
            ).fetchall()
        live = {str(row["id"]) for row in rows}
        return [p for p in points if str((p.payload or {})["file_id"]) in live]  # ruling C3

    async def search(
        self, org_id: str, kb: KnowledgeBase, query: str, filters: SearchFilters
    ) -> SearchAnswer:
        with _safe_span(
            self._tracer, "rag.retrieval.search", {ATTR_SPAN_KIND: SPAN_KIND_RETRIEVER, "kb_id": str(kb.id)}
        ) as span:
            if self._trace_content:
                span.set_attribute(ATTR_INPUT_VALUE, query)
            rerank_model = await self._rerank_model() if self._rerank_enabled else None
            embedding_model = await self._models.model_handle(kb.embedding_model_id)
            dense = (await self._embed_query(embedding_model, query, kb.embedding_dimensions_requested))[0]
            # The sparse encode and the Qdrant query were ~0.6 s of untraced time inside this span.
            with _safe_span(self._tracer, "rag.retrieval.sparse_encode", {ATTR_SPAN_KIND: SPAN_KIND_CHAIN}):
                sparse = await asyncio.to_thread(self._sparse.encode_query, query)
            conditions = []
            if filters.file_ids:
                conditions.append(any_condition(FIELD_FILE, [str(f) for f in filters.file_ids]))
            if filters.doc_types:
                conditions.append(any_condition(FIELD_DOC_TYPE, list(filters.doc_types)))
            with _safe_span(
                self._tracer, "rag.retrieval.hybrid_query", {ATTR_SPAN_KIND: SPAN_KIND_RETRIEVER}
            ):
                points = await self._store.hybrid_query(
                    kb.collection_name,
                    tenant_filter(org_id, kb.id, *conditions),
                    dense,
                    sparse,
                    dense_limit=self._dense_limit,
                    sparse_limit=self._sparse_limit,
                    limit=self._fused_limit,
                )
            candidates = await self._live(org_id, points)
            span.set_attribute(ATTR_CANDIDATES, len(candidates))
            if not candidates:
                return SearchAnswer([], insufficient_evidence=True)
            kept = await self._order(span, rerank_model, query, candidates)
            span.set_attribute(ATTR_RESULTS, len(kept))
            results = [_result(n, point, score) for n, (point, score) in enumerate(kept, start=1)]
            return SearchAnswer(results, insufficient_evidence=not results)

    async def search_conversation(self, org_id: str, conversation_id: str, query: str) -> SearchAnswer:
        with _safe_span(self._tracer, "rag.attachment.search", {ATTR_SPAN_KIND: SPAN_KIND_RETRIEVER}) as span:
            if self._trace_content:
                span.set_attribute(ATTR_INPUT_VALUE, query)
            async with self._pool.connection() as conn:
                rows = await (
                    await conn.execute(
                        b"SELECT id,embedding_model_id,embedding_dims FROM chat_attachments "
                        b"WHERE org_id=%s AND conversation_id=%s AND status='ready' AND mode='indexed' "
                        b"AND deleted_at IS NULL AND expires_at>now()",
                        (org_id, conversation_id),
                    )
                ).fetchall()
            sparse = await asyncio.to_thread(self._sparse.encode_query, query)
            points = []
            pins = {(r["embedding_model_id"], r["embedding_dims"]) for r in rows}
            for model_id, dims in pins:
                if model_id is None or dims is None:
                    raise AppError(ErrorCode.ATTACHMENT_NOT_READY)
                model = await self._models.model_handle(model_id)
                dense = (await self._embed_query(model, query, dims))[0]
                points.extend(
                    await self._store.hybrid_query(
                        collection_name_for(model_id, dims),
                        conversation_filter(org_id, conversation_id),
                        dense,
                        sparse,
                        dense_limit=self._dense_limit,
                        sparse_limit=self._sparse_limit,
                        limit=self._fused_limit,
                    )
                )
            points.sort(key=lambda p: p.score, reverse=True)
            live = {str(row["id"]) for row in rows}
            candidates = [p for p in points if str((p.payload or {}).get("attachment_id")) in live]
            span.set_attribute(ATTR_CANDIDATES, len(candidates))
            if not candidates:
                return SearchAnswer([], insufficient_evidence=True)
            rerank_model = await self._rerank_model() if self._rerank_enabled else None
            kept = await self._order(span, rerank_model, query, candidates)
            results = [_result(n, p, score) for n, (p, score) in enumerate(kept, start=1)]
            span.set_attribute(ATTR_RESULTS, len(results))
            return SearchAnswer(results, insufficient_evidence=not results)

    def _fused_order(self, candidates: Sequence[ScoredPoint]) -> list[tuple[ScoredPoint, float]]:
        # No floor: RRF scores say nothing about relevance, so every fused neighbour is evidence (the eval
        # reports what that does to the no-evidence questions).
        return [(point, point.score) for point in candidates[: self._result_limit]]

    async def _order(
        self, span: Span, model: ModelHandle | None, query: str, candidates: Sequence[ScoredPoint]
    ) -> list[tuple[ScoredPoint, float]]:
        if not self._rerank_enabled:
            return self._fused_order(candidates)
        if model is None:
            return self._fallback(
                span, FALLBACK_ROLE_NOT_ASSIGNED, candidates, ErrorCode.LLM_ROLE_NOT_ASSIGNED
            )
        try:
            return await self._rerank(model, query, candidates)
        except AppError as exc:
            # A refusal (bad key, bad request) must surface: a silent fallback would hide it.
            if not exc.retryable():
                raise
            return self._fallback(span, FALLBACK_RERANK_FAILED, candidates, exc.code)

    def _fallback(
        self, span: Span, reason: str, candidates: Sequence[ScoredPoint], code: ErrorCode
    ) -> list[tuple[ScoredPoint, float]]:
        span.set_attribute(ATTR_RERANK_FALLBACK, True)
        log.warning("rerank fallback", reason=reason, error_code=code.value)
        return self._fused_order(candidates)

    async def _rerank(
        self, model: ModelHandle, query: str, candidates: Sequence[ScoredPoint]
    ) -> list[tuple[ScoredPoint, float]]:
        with _safe_span(self._tracer, "rag.retrieval.rerank", {ATTR_SPAN_KIND: SPAN_KIND_RERANKER}):
            scores = await self._reranker.rerank(
                model, query, [str((c.payload or {})["text"]) for c in candidates], self._result_limit
            )
        # Decision probabilities and provider relevance scores sit on different scales (Review Focus 1).
        floor = self._min_score_decision if rerank_kind(model) is RerankKind.DECISION else self._min_score
        ranked = sorted(scores, key=lambda s: s.score, reverse=True)
        return [(candidates[s.index], s.score) for s in ranked if s.score >= floor][: self._result_limit]
