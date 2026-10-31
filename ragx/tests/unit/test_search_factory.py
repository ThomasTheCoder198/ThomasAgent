from types import SimpleNamespace
from typing import Any

import pytest

from thomas_ragx.platform.config import Config
from thomas_ragx.retrieval import factory


def test_create_search_service_passes_the_metrics_recorder_to_embedder_and_reranker(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    seen: dict[str, Any] = {}

    class FakeEmbedder:
        def __init__(self, _retrying: object, *, metrics: object) -> None:
            seen["embedder"] = metrics

    class FakeReranker:
        def __init__(self, _retrying: object, *, metrics: object, timeout_seconds: float) -> None:
            seen["reranker"] = metrics
            seen["timeout_seconds"] = timeout_seconds

    monkeypatch.setattr(factory, "LiteLLMEmbedder", FakeEmbedder)
    monkeypatch.setattr(factory, "LiteLLMReranker", FakeReranker)
    recorder: Any = object()
    resources: Any = SimpleNamespace(pool=object(), qdrant=object())
    config = Config(minio_access_key="a", minio_secret_key="s")
    factory.create_search_service(config, resources, object(), object(), recorder)  # type: ignore[arg-type]
    assert seen["embedder"] is recorder and seen["reranker"] is recorder
    assert seen["timeout_seconds"] == config.tool_timeout_ms / 1000


def test_create_search_service_routes_both_reranker_kinds_with_the_rerank_settings() -> None:
    from thomas_ragx.providers.decision_rerank import DecisionReranker
    from thomas_ragx.retrieval.rerank import LiteLLMReranker
    from thomas_ragx.retrieval.rerank_router import RerankKind, RoutingReranker

    resources: Any = SimpleNamespace(pool=object(), qdrant=object())
    config = Config(
        minio_access_key="a",
        minio_secret_key="s",
        rerank_enabled=False,
        rerank_min_score_decision=0.7,
        rerank_decision_batch=12,
    )
    service = factory.create_search_service(config, resources, object(), object(), object())  # type: ignore[arg-type]
    reranker = service._reranker
    assert isinstance(reranker, RoutingReranker)
    assert isinstance(reranker._by_kind[RerankKind.PROVIDER], LiteLLMReranker)
    decision = reranker._by_kind[RerankKind.DECISION]
    assert isinstance(decision, DecisionReranker) and decision._batch_size == 12
    assert service._rerank_enabled is False and service._min_score_decision == 0.7
