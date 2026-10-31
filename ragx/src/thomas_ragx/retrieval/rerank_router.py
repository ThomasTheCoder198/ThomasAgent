from collections.abc import Sequence
from enum import StrEnum

from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.model import Capability, ModelHandle
from thomas_ragx.retrieval.rerank import Reranker, RerankScore


class RerankKind(StrEnum):
    PROVIDER = "provider"
    DECISION = "decision"


def rerank_kind(model: ModelHandle) -> RerankKind:
    """A model that can rerank is a provider reranker even if it also decides; scales differ per kind."""
    capabilities = model.record.capabilities
    if Capability.RERANK in capabilities:
        return RerankKind.PROVIDER
    if Capability.DECISION in capabilities:
        return RerankKind.DECISION
    raise AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)


class RoutingReranker:
    """One seam for both kinds, so SearchService holds a single Reranker."""

    def __init__(self, provider: Reranker, decision: Reranker) -> None:
        self._by_kind = {RerankKind.PROVIDER: provider, RerankKind.DECISION: decision}

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        return await self._by_kind[rerank_kind(model)].rerank(model, query, documents, top_n)
