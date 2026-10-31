from collections.abc import Sequence
from pathlib import Path
from typing import Any
from unittest.mock import Mock
from uuid import UUID

import pytest
from minio import Minio
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter
from qdrant_client import AsyncQdrantClient

from tests.integration.search_support import (
    assign_decision_rerank_model,
    assign_fake_rerank_model,
    fused_candidates,
    indexed_corpus,
    registry_for,
    search_service_for,
)
from tests.rag_fakes import FakeReranker
from thomas_ragx.db.pool import Pool
from thomas_ragx.kb import repository as kbs
from thomas_ragx.kb.model import KnowledgeBase
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.model import Capability, ModelHandle, Role
from thomas_ragx.retrieval import search_service as search_module
from thomas_ragx.retrieval.rerank import RerankScore
from thomas_ragx.retrieval.search_service import SearchFilters

pytestmark = pytest.mark.integration
ORG = "org-search"


class FixedScores:
    """Scores candidate i with a fixed value (0.0 when not listed): no provider, no randomness."""

    def __init__(self, scores: dict[int, float]) -> None:
        self._scores = scores

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        return [RerankScore(i, self._scores.get(i, 0.0)) for i in range(len(documents))]


class RecordingScores:
    def __init__(self) -> None:
        self.documents: list[str] = []

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        self.documents = list(documents)
        return [RerankScore(i, 1.0) for i in range(len(documents))]


class Raises:
    def __init__(self, error: Exception) -> None:
        self._error = error

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        raise self._error


def _chunk_ids(points: Sequence[Any]) -> list[str]:
    return [str((p.payload or {})["chunk_id"]) for p in points]


async def _kb(pool: Pool, kb_id: UUID) -> KnowledgeBase:
    async with pool.connection() as conn:
        kb = await kbs.get_kb(conn, ORG, kb_id)
        assert kb is not None
        return kb


async def test_search_labels_blocks_with_their_text_and_locator(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    service = search_service_for(pool, qdrant, tmp_path, registry)
    answer = await service.search(
        ORG, await _kb(pool, corpus.kb_id), "Được đổi trả hàng trong bao lâu?", SearchFilters()
    )
    assert not answer.insufficient_evidence and 1 <= len(answer.results) <= 8
    first = answer.results[0]
    assert first.source == 1 and first.blocks[0].label == "[1.1]"
    assert any("7 ngày" in block.text for result in answer.results for block in result.blocks)
    async with pool.connection() as conn:
        for source, result in enumerate(answer.results, start=1):
            assert result.source == source and result.blocks
            for index, block in enumerate(result.blocks, start=1):
                assert block.label == f"[{source}.{index}]"
                stored = await (
                    await conn.execute(
                        b"SELECT text, locator FROM doc_blocks WHERE file_id = %s AND block_id = %s",
                        (result.file_id, block.block_id),
                    )
                ).fetchone()
                assert stored is not None
                assert (stored["text"], stored["locator"]) == (block.text, block.locator)


async def test_an_unassigned_rerank_role_falls_back_to_fused_order(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    reranker = FakeReranker()
    service = search_service_for(pool, qdrant, tmp_path, registry_for(pool), reranker=reranker)
    kb = await _kb(pool, corpus.kb_id)
    expected = await fused_candidates(service, ORG, kb, "bảo hành")
    log = Mock()  # the module logger may already be cached by earlier tests, so capture_logs cannot see it
    monkeypatch.setattr(search_module, "log", log)
    answer = await service.search(ORG, kb, "bảo hành", SearchFilters())
    assert expected and not answer.insufficient_evidence
    assert [r.chunk_id for r in answer.results] == _chunk_ids(expected[: service._result_limit])
    assert reranker.calls == 0
    log.warning.assert_called_once_with(
        "rerank fallback", reason="role_not_assigned", error_code=ErrorCode.LLM_ROLE_NOT_ASSIGNED.value
    )


async def test_a_decision_only_rerank_model_is_accepted_and_uses_the_decision_floor(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_decision_rerank_model(registry)
    service = search_service_for(
        pool,
        qdrant,
        tmp_path,
        registry,
        reranker=FixedScores({0: 0.4, 1: 0.9}),
        min_score=0.1,
        min_score_decision=0.5,
    )
    kb = await _kb(pool, corpus.kb_id)
    expected = await fused_candidates(service, ORG, kb, "bảo hành")
    answer = await service.search(ORG, kb, "bảo hành", SearchFilters())
    # 0.4 is under the decision floor 0.5 although the provider floor 0.1 would have kept it.
    assert [r.chunk_id for r in answer.results] == _chunk_ids(expected[1:2])
    assert not answer.insufficient_evidence


async def test_a_provider_reranker_keeps_the_provider_floor(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    service = search_service_for(
        pool,
        qdrant,
        tmp_path,
        registry,
        reranker=FixedScores({0: 0.4, 1: 0.9}),
        min_score=0.1,
        min_score_decision=0.5,
    )
    answer = await service.search(ORG, await _kb(pool, corpus.kb_id), "bảo hành", SearchFilters())
    assert len(answer.results) == 2, "0.4 clears the provider floor 0.1"


async def test_a_decision_floor_that_drops_everything_means_insufficient_evidence(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_decision_rerank_model(registry)
    service = search_service_for(
        pool, qdrant, tmp_path, registry, reranker=FixedScores({0: 0.2, 1: 0.3}), min_score_decision=0.5
    )
    answer = await service.search(ORG, await _kb(pool, corpus.kb_id), "bảo hành", SearchFilters())
    assert answer.results == [] and answer.insufficient_evidence


async def test_rerank_disabled_returns_fused_order_with_no_floor_and_calls_no_reranker(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    reranker = FakeReranker()
    service = search_service_for(
        pool, qdrant, tmp_path, registry_for(pool), reranker=reranker, rerank_enabled=False
    )
    kb = await _kb(pool, corpus.kb_id)
    expected = await fused_candidates(service, ORG, kb, "bảo hành")
    answer = await service.search(ORG, kb, "bảo hành", SearchFilters())
    assert [r.chunk_id for r in answer.results] == _chunk_ids(expected[: service._result_limit])
    assert [r.source for r in answer.results] == list(range(1, len(answer.results) + 1))
    assert reranker.calls == 0
    # With no floor an unrelated query still returns its fused neighbours: the cost of "no rerank".
    unrelated = await service.search(ORG, kb, "zxqv wplk", SearchFilters())
    assert unrelated.insufficient_evidence is (not await fused_candidates(service, ORG, kb, "zxqv wplk"))


async def test_a_retryable_rerank_failure_falls_back_to_fused_order_and_logs_once(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    exporter = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    service = search_service_for(
        pool,
        qdrant,
        tmp_path,
        registry,
        reranker=Raises(AppError(ErrorCode.PROVIDER_UNAVAILABLE, retry_after="3")),
        tracer=provider.get_tracer(__name__),
    )
    kb = await _kb(pool, corpus.kb_id)
    expected = await fused_candidates(service, ORG, kb, "bảo hành")
    log = Mock()  # the module logger may already be cached by earlier tests, so capture_logs cannot see it
    monkeypatch.setattr(search_module, "log", log)
    try:
        answer = await service.search(ORG, kb, "bảo hành", SearchFilters())
        assert not answer.insufficient_evidence
        assert [r.chunk_id for r in answer.results] == _chunk_ids(expected[: service._result_limit])
        log.warning.assert_called_once_with(
            "rerank fallback", reason="rerank_failed", error_code=ErrorCode.PROVIDER_UNAVAILABLE.value
        )
        search_span = next(s for s in exporter.get_finished_spans() if s.name == "rag.retrieval.search")
        assert search_span.attributes is not None
        assert search_span.attributes["retrieval.rerank_fallback"] is True
    finally:
        provider.shutdown()


async def test_a_rejected_provider_does_not_fall_back(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    service = search_service_for(
        pool, qdrant, tmp_path, registry, reranker=Raises(AppError(ErrorCode.LLM_PROVIDER_REJECTED))
    )
    with pytest.raises(AppError) as caught:
        await service.search(ORG, await _kb(pool, corpus.kb_id), "bảo hành", SearchFilters())
    assert caught.value.code is ErrorCode.LLM_PROVIDER_REJECTED, "a silent fallback would hide a bad key"


async def test_a_model_that_cannot_rerank_is_refused(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    seeded = (await registry.roles())[Role.EMBEDDING]
    assert seeded is not None
    # The registry refuses a chat model on the rerank role, so reach the guard through a stand-in source.
    chat = await registry.add_manual_model(
        seeded.provider_id, "plain-chat", frozenset({Capability.CHAT}), None, None
    )
    handle = await registry.model_handle(chat.id)

    class Source:
        async def model_handle(self, model_id: UUID) -> ModelHandle:
            return await registry.model_handle(model_id)

        async def role_handle(self, role: Role) -> ModelHandle:
            return handle

    service = search_service_for(pool, qdrant, tmp_path, registry)
    service._models = Source()
    with pytest.raises(AppError) as caught:
        await service.search(ORG, await _kb(pool, corpus.kb_id), "bảo hành", SearchFilters())
    assert caught.value.code is ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH


@pytest.mark.parametrize("decision", [False, True])
async def test_org_b_never_sees_org_as_chunks_under_either_reranker(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
    decision: bool,
) -> None:
    corpus_a = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path / "a", "org-search-a")
    corpus_b = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path / "b", "org-search-b")
    registry = registry_for(pool)
    await (assign_decision_rerank_model if decision else assign_fake_rerank_model)(registry)
    seen = RecordingScores()
    service = search_service_for(pool, qdrant, tmp_path / "b", registry, reranker=seen)
    async with pool.connection() as conn:
        kb_b = await kbs.get_kb(conn, "org-search-b", corpus_b.kb_id)
    assert kb_b is not None
    answer = await service.search("org-search-b", kb_b, "đổi trả hàng 7 ngày", SearchFilters())
    assert answer.results
    assert {r.file_id for r in answer.results} <= set(corpus_b.file_ids.values())
    assert not {r.file_id for r in answer.results} & set(corpus_a.file_ids.values())
    assert seen.documents, "the reranker was called with org B's candidates only"


async def test_search_drops_points_of_deleted_files(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    returns = corpus.file_ids["chinh-sach-doi-tra.md"]
    async with pool.connection() as conn:  # deleted, purge not run yet: its points still exist
        await conn.execute(b"UPDATE kb_files SET deleted_at = now() WHERE id = %s", (returns,))
    answer = await search_service_for(pool, qdrant, tmp_path, registry).search(
        ORG, await _kb(pool, corpus.kb_id), "đổi trả hàng 7 ngày", SearchFilters()
    )
    assert returns not in {r.file_id for r in answer.results}


async def test_filters_narrow_to_files(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    only = corpus.file_ids["quy-che-nhan-su.md"]
    answer = await search_service_for(pool, qdrant, tmp_path, registry).search(
        ORG, await _kb(pool, corpus.kb_id), "ngày", SearchFilters(file_ids=(only,))
    )
    assert answer.results and not answer.insufficient_evidence
    assert {r.file_id for r in answer.results} == {only}


async def test_unrelated_query_means_insufficient_evidence(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    answer = await search_service_for(pool, qdrant, tmp_path, registry).search(
        ORG, await _kb(pool, corpus.kb_id), "zxqv wplk", SearchFilters()
    )
    assert answer.results == [] and answer.insufficient_evidence


async def test_search_spans_hide_the_query_by_default(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    exporter = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    service = search_service_for(pool, qdrant, tmp_path, registry, tracer=provider.get_tracer(__name__))
    await service.search(ORG, await _kb(pool, corpus.kb_id), "lõi lọc bảo hành", SearchFilters())
    spans = exporter.get_finished_spans()
    assert {s.name for s in spans} >= {"rag.retrieval.search", "rag.retrieval.rerank"}
    for span in spans:
        for payload in (str(span.attributes), str(span.events), str(span.status.description)):
            assert "lõi lọc" not in payload


async def test_search_traces_the_sparse_encode_and_the_qdrant_query(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    exporter = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    service = search_service_for(pool, qdrant, tmp_path, registry, tracer=provider.get_tracer(__name__))
    await service.search(ORG, await _kb(pool, corpus.kb_id), "lõi lọc bảo hành", SearchFilters())
    spans = {s.name: s for s in exporter.get_finished_spans()}
    parent = spans["rag.retrieval.search"].context.span_id
    for name in ("rag.retrieval.sparse_encode", "rag.retrieval.hybrid_query"):
        assert name in spans, "the search step must not leave a gap in the trace"
        assert spans[name].parent is not None and spans[name].parent.span_id == parent


async def test_search_error_spans_hide_content_in_events_and_status(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    from opentelemetry.trace import StatusCode

    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    exporter = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    service = search_service_for(pool, qdrant, tmp_path, registry, tracer=provider.get_tracer(__name__))
    marker = "synthetic-private-query-document-key"

    async def failed(*args: Any, **kwargs: Any) -> Any:
        raise RuntimeError(marker)

    monkeypatch.setattr(service._reranker, "rerank", failed)
    try:
        with pytest.raises(RuntimeError):
            await service.search(ORG, await _kb(pool, corpus.kb_id), "ngay " + marker, SearchFilters())
        spans = exporter.get_finished_spans()
        assert {span.name for span in spans} >= {"rag.retrieval.search", "rag.retrieval.rerank"}
        for span in spans:
            # The sparse-encode and Qdrant spans finish before the failing rerank; only its path is an error.
            if span.name in {"rag.retrieval.search", "rag.retrieval.rerank"}:
                assert span.status.status_code is StatusCode.ERROR
            for payload in (str(span.attributes), str(span.events), str(span.status.description)):
                assert marker not in payload
    finally:
        provider.shutdown()
