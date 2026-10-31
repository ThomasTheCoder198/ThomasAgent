from collections.abc import Sequence
from dataclasses import replace

import pytest

from tests.unit.test_embedder import _handle
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.model import Capability, ModelHandle
from thomas_ragx.retrieval.rerank import RerankScore
from thomas_ragx.retrieval.rerank_router import RerankKind, RoutingReranker, rerank_kind


def _model(capabilities: set[Capability]) -> ModelHandle:
    original = _handle()
    return replace(original, record=replace(original.record, capabilities=frozenset(capabilities)))


class _Recorder:
    def __init__(self) -> None:
        self.calls = 0

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        self.calls += 1
        return [RerankScore(0, 1.0)]


def test_rerank_kind_prefers_rerank_capability_over_decision() -> None:
    assert rerank_kind(_model({Capability.RERANK, Capability.DECISION})) is RerankKind.PROVIDER
    assert rerank_kind(_model({Capability.RERANK})) is RerankKind.PROVIDER
    assert rerank_kind(_model({Capability.DECISION})) is RerankKind.DECISION


def test_rerank_kind_refuses_a_model_that_can_do_neither() -> None:
    with pytest.raises(AppError) as err:
        rerank_kind(_model({Capability.CHAT}))
    assert err.value.code is ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH


async def test_routing_reranker_dispatches_by_kind() -> None:
    provider, decision = _Recorder(), _Recorder()
    router = RoutingReranker(provider, decision)
    await router.rerank(_model({Capability.RERANK}), "q", ["a"], top_n=1)
    await router.rerank(_model({Capability.DECISION}), "q", ["a"], top_n=1)
    assert (provider.calls, decision.calls) == (1, 1)
