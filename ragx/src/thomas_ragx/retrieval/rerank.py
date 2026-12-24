from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass
from math import isfinite
from time import perf_counter
from typing import Any, Final, Protocol

import litellm
import structlog
from structlog.contextvars import get_contextvars
from tenacity import AsyncRetrying

from thomas_ragx.platform.constants import OUTCOME_ERROR, OUTCOME_SUCCESS
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND
from thomas_ragx.providers.litellm_errors import to_app_error
from thomas_ragx.providers.openrouter_rerank import rerank as openrouter_rerank
from thomas_ragx.providers.usage import (
    OPERATION_RERANK,
    CallDetail,
    record_input_only_usage,
    rerank_meta_usage,
)
from thomas_ragx.registry.model import ModelHandle, ProviderKind

RESULT_INDEX: Final = "index"
RESULT_SCORE: Final = "relevance_score"
log = structlog.get_logger(__name__)


@dataclass(frozen=True)
class RerankScore:
    index: int
    score: float


class Reranker(Protocol):
    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]: ...


class RerankRecorder(Protocol):
    def observe_rerank_call(self, kind: str, outcome: str, duration_seconds: float) -> None: ...


def _finite_score(value: Any) -> float:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
    try:
        score = float(value)
    except OverflowError:
        raise AppError(ErrorCode.LLM_PROVIDER_REJECTED) from None
    if not isfinite(score):
        raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
    return score


def _validated_scores(results: Any, document_count: int) -> list[RerankScore]:
    if results is None:
        return []
    if not isinstance(results, list):
        raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
    scores = []
    seen: set[int] = set()
    for result in results:
        if not isinstance(result, Mapping):
            raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
        index = result.get(RESULT_INDEX)
        # Provider indices select evidence, so coercion or duplicates could change the cited passage.
        if (
            isinstance(index, bool)
            or not isinstance(index, int)
            or not 0 <= index < document_count
            or index in seen
        ):
            raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
        seen.add(index)
        scores.append(RerankScore(index, _finite_score(result.get(RESULT_SCORE))))
    return scores


class LiteLLMReranker:
    def __init__(
        self,
        retrying_factory: Callable[[], AsyncRetrying],
        *,
        metrics: RerankRecorder,
        timeout_seconds: float,
    ) -> None:
        self._retrying = retrying_factory
        self._metrics = metrics
        self._timeout_seconds = timeout_seconds

    @staticmethod
    def _detail(outcome: str, error_code: str, started: float, units: int) -> CallDetail:
        duration_ms = round((perf_counter() - started) * MILLISECONDS_PER_SECOND)
        return CallDetail(OPERATION_RERANK, outcome, error_code, duration_ms, units)

    async def _call(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        started = perf_counter()
        outcome = OUTCOME_ERROR
        error_code = ""
        reported: Any = None
        billed = False

        def capture(usage: Any) -> None:
            nonlocal reported, billed
            reported, billed = usage, True

        try:
            if model.access.kind is ProviderKind.OPENROUTER:
                results = await openrouter_rerank(
                    model.access,
                    model.record.name,
                    query,
                    documents,
                    top_n,
                    timeout_seconds=self._timeout_seconds,
                    on_usage=capture,
                )
            else:
                response = await litellm.arerank(
                    model=model.litellm_model,
                    query=query,
                    documents=list(documents),
                    top_n=top_n,
                    api_key=model.access.api_key.get_secret_value() if model.access.api_key else None,
                    api_base=model.access.base_url or None,
                )
                results = response.results
                capture(rerank_meta_usage(getattr(response, "meta", None)))
            scores = _validated_scores(results, len(documents))
        except Exception as exc:
            failure = to_app_error(exc)
            error_code = failure.code.value
            raise failure from None
        else:
            outcome = OUTCOME_SUCCESS
            return scores
        finally:
            duration = perf_counter() - started
            if billed:  # the provider billed the call even when ragx then rejects the answer
                record_input_only_usage(
                    model, reported, self._detail(outcome, error_code, started, len(documents))
                )
            self._metrics.observe_rerank_call(model.access.kind.value, outcome, duration)
            log.info(
                "rerank call completed",
                kind=model.access.kind.value,
                outcome=outcome,
                request_id=get_contextvars().get("request_id", ""),
                duration_ms=duration * MILLISECONDS_PER_SECOND,
            )

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        async for attempt in self._retrying():
            with attempt:
                return await self._call(model, query, documents, top_n)
        raise AssertionError("unreachable: retrying reraises")  # pragma: no cover
