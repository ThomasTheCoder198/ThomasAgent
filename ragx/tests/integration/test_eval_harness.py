from pathlib import Path
from typing import Any

import pytest
from minio import Minio
from qdrant_client import AsyncQdrantClient

from tests.integration.search_support import (
    assign_fake_rerank_model,
    indexed_corpus,
    registry_for,
    search_service_for,
)
from tests.rag_fakes import FakeReranker, HashEmbedder
from thomas_ragx.db.pool import Pool
from thomas_ragx.eval.golden import GoldenItem, Turn, load_golden
from thomas_ragx.eval.runner import EvalRunner
from thomas_ragx.kb import repository as kbs
from thomas_ragx.providers.usage import record_input_only_usage, record_usage
from thomas_ragx.registry.model import ModelHandle
from thomas_ragx.retrieval.rerank import RerankScore
from thomas_ragx.retrieval.search_service import SearchAnswer

pytestmark = pytest.mark.integration
ORG = "org-eval"
GOLDEN = Path(__file__).resolve().parents[1] / "eval" / "synthetic.jsonl"
RECALL_AT_5_FLOOR = 0.7  # synthetic set with fake models; record the real value in the task report


async def test_eval_harness_reports_metrics_on_the_synthetic_set(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    async with pool.connection() as conn:
        kb = await kbs.get_kb(conn, ORG, corpus.kb_id)
    assert kb is not None
    report = await EvalRunner(pool, search_service_for(pool, qdrant, tmp_path, registry)).run(
        ORG, kb, load_golden(GOLDEN)
    )
    data = report.to_json()
    legacy = data["legacy"]  # the pre-M6 keys stay for one release
    assert (legacy["items"], legacy["scored"], legacy["unresolved"]) == (34, 30, [])
    assert legacy["recall"]["5"] >= RECALL_AT_5_FLOOR and legacy["recall"]["8"] >= legacy["recall"]["5"]
    assert 0.0 < legacy["mrr"] <= 1.0
    assert legacy["locatorAccuracy"] == 1.0  # payload locators come from the same parse as doc_blocks
    assert legacy["noEvidenceRate"] is not None and data["latencyMs"]["p95"] >= data["latencyMs"]["p50"]
    assert legacy["ingest"]["files"] == 5 and legacy["ingest"]["filesPerMinute"] > 0
    assert data["schema"] == "m6-report/1" and data["counts"] == {
        "items": 34,
        "scored": 34,
        "skippedFollowUp": 0,
    }
    assert data["metrics"]["recall@5"]["n"] == 30 and data["metrics"]["noEvidenceRate"]["n"] == 4
    assert data["metrics"]["recall@5"]["value"] == legacy["recall"]["5"]
    assert "category:A2" in data["slices"] and data["sliceIds"]["lang:vi"]


async def test_eval_ignores_files_search_cannot_return(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    await assign_fake_rerank_model(registry)
    broken = "chinh-sach-doi-tra.md"
    async with pool.connection() as conn:
        await conn.execute(b"UPDATE kb_files SET status = 'failed' WHERE id = %s", (corpus.file_ids[broken],))
        kb = await kbs.get_kb(conn, ORG, corpus.kb_id)
    assert kb is not None
    items = load_golden(GOLDEN)
    report = await EvalRunner(pool, search_service_for(pool, qdrant, tmp_path, registry)).run(ORG, kb, items)
    expected_unresolved = sorted({i.id for i in items if any(e.file == broken for e in i.expected)})
    assert expected_unresolved
    assert report.unresolved == expected_unresolved


class _NothingSearch:
    async def search(self, *_: Any) -> SearchAnswer:
        return SearchAnswer([], insufficient_evidence=True)


async def test_an_item_that_retrieves_nothing_still_scores_zero_and_keeps_its_id(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    async with pool.connection() as conn:
        kb = await kbs.get_kb(conn, ORG, corpus.kb_id)
    assert kb is not None
    items = load_golden(GOLDEN)
    data = (await EvalRunner(pool, _NothingSearch()).run(ORG, kb, items)).to_json()  # type: ignore[arg-type]
    locator = data["metrics"]["locatorAccuracy"]["perItem"]
    assert len(locator) == 30 and {p["score"] for p in locator} == {
        0.0
    }  # applicability depends only on the set
    assert [p["id"] for p in locator] == [i.id for i in items if i.expected]


async def test_follow_up_items_are_skipped_and_counted(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    async with pool.connection() as conn:
        kb = await kbs.get_kb(conn, ORG, corpus.kb_id)
    assert kb is not None
    follow = GoldenItem(
        "fu-1", "vi", "A3", "Còn thẻ quà tặng thì sao?", (), history=(Turn("user", "đổi trả?"),)
    )
    data = (
        await EvalRunner(pool, _NothingSearch()).run(ORG, kb, [*load_golden(GOLDEN)[:2], follow])
    ).to_json()  # type: ignore[arg-type]
    assert data["counts"] == {"items": 3, "scored": 2, "skippedFollowUp": 1}
    assert all(p["id"] != "fu-1" for m in data["metrics"].values() for p in m["perItem"])
    assert "fu-1" in data["sliceIds"]["category:A3"]  # sliceIds hold the whole set, perItem only what ran


class _UsageEmbedder(HashEmbedder):
    """Provider cost on the embedding call (usage.cost)."""

    async def embed(self, model: ModelHandle, texts: Any) -> list[list[float]]:
        record_usage(model, cost=0.0002, input_tokens=10, output_tokens=0)
        return await super().embed(model, texts)


class _UsageReranker(FakeReranker):
    """Only token counts on the rerank call, like a provider that returns no cost."""

    async def rerank(self, model: ModelHandle, query: str, documents: Any, top_n: int) -> list[RerankScore]:
        record_input_only_usage(model, {"prompt_tokens": 1000})
        return await super().rerank(model, query, documents, top_n)


async def _priced_cost(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
    *,
    priced: bool,
) -> dict[str, Any]:
    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    registry = registry_for(pool)
    rerank_model = await assign_fake_rerank_model(registry)
    if priced:
        async with pool.connection() as conn:
            await conn.execute(
                b"UPDATE models SET input_cost_per_token = %s, output_cost_per_token = %s WHERE id = %s",
                (1e-7, 4e-7, rerank_model.id),
            )
    async with pool.connection() as conn:
        kb = await kbs.get_kb(conn, ORG, corpus.kb_id)
    assert kb is not None
    search = search_service_for(pool, qdrant, tmp_path, registry)
    search._embedder = _UsageEmbedder(1536)
    search._reranker = _UsageReranker()
    items = [i for i in load_golden(GOLDEN) if i.expected][:4]
    return (await EvalRunner(pool, search).run(ORG, kb, items)).to_json()["cost"]


async def test_the_retrieval_report_prices_every_call_of_a_run(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    cost = await _priced_cost(pool, minio_config, minio, qdrant, tmp_path, priced=True)
    assert cost["priced"] == {"provider": 4, "price": 4} and cost["unpricedCalls"] == 0
    assert cost["perRunUsd"] == pytest.approx((4 * 0.0002 + 4 * 1000 * 1e-7) / 4)


async def test_a_rerank_model_without_a_price_leaves_its_calls_unpriced(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    cost = await _priced_cost(pool, minio_config, minio, qdrant, tmp_path, priced=False)
    assert cost["unpricedCalls"] == 4 and cost["priced"] == {"provider": 4, "price": 0}


async def test_the_stack_measure_source_reads_files_spans_and_vectors(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    import httpx

    from thomas_ragx.eval.measure_source import StackMeasureSource
    from thomas_ragx.eval.measures import build_measures

    corpus = await indexed_corpus(pool, minio_config, minio, qdrant, tmp_path, ORG)
    async with pool.connection() as conn:
        await conn.execute(b"UPDATE kb_files SET page_count = 2 WHERE kb_id = %s", (corpus.kb_id,))
    spans = []
    for number, file_id in enumerate(corpus.file_ids.values()):
        trace = f"trace-{number}"
        spans.append(
            {
                "name": "rag.ingest.parse",
                "context": {"trace_id": trace, "span_id": f"p{number}"},
                "start_time": "2026-10-28T10:00:00+00:00",
                "end_time": "2026-10-28T10:00:04+00:00",
                "attributes": {"kb_id": str(corpus.kb_id), "file_id": str(file_id)},
            }
        )
        if number == 0:  # one Datalab parse of 50 cents; the rest parsed locally
            spans.append(
                {
                    "name": "rag.parse.datalab",
                    "context": {"trace_id": trace, "span_id": "d0"},
                    "start_time": "2026-10-28T10:00:00+00:00",
                    "end_time": "2026-10-28T10:00:03+00:00",
                    "attributes": {"parse.cost_cents": 50.0, "parse.page_count": 2},
                }
            )
    phoenix = httpx.AsyncClient(
        transport=httpx.MockTransport(
            lambda _: httpx.Response(200, json={"data": spans, "next_cursor": None})
        ),
        base_url="http://phoenix:6006",
    )
    source = StackMeasureSource(pool, qdrant, phoenix, org_id=ORG, project="thomas-ragx")
    measures = await build_measures(source, corpus.kb_id)
    assert (
        measures["parseCostUsdPerPage"]["value"] == pytest.approx(0.5 / 10)
        and measures["parseCostUsdPerPage"]["n"] == 10
    )
    assert measures["ingestSecondsPerPage"]["value"] == pytest.approx(20.0 / 10)
    assert (
        measures["vectorStorageBytesPerChunk"]["value"] == 1536 * 4
        and measures["vectorStorageBytesPerChunk"]["n"] > 0
    )
    assert (
        len(measures["parseCostUsdPerPage"]["ids"]) == 5 and measures["parseCostUsdPerPage"]["unpriced"] == 0
    )
