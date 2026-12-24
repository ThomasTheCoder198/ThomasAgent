import http
from collections.abc import Callable, Mapping, Sequence
from math import isfinite
from time import perf_counter
from typing import Any, Final

import httpx
import structlog
from structlog.contextvars import get_contextvars
from tenacity import AsyncRetrying

from thomas_ragx.platform.constants import (
    HTTP_STATUS_RATE_LIMITED,
    HTTP_STATUS_SERVER_ERROR,
    OUTCOME_ERROR,
    OUTCOME_SUCCESS,
)
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.retry import RETRY_AFTER_HEADER
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND
from thomas_ragx.providers.usage import OPERATION_RERANK, CallDetail, record_reported_usage
from thomas_ragx.registry.model import ModelHandle
from thomas_ragx.retrieval.rerank import RerankRecorder, RerankScore

# OpenRouter's alpha Decisions API, the endpoint core reaches through Genkit's System One plugin. The URL is
# fixed because a built-in provider has no editable base URL in ragx.
DECISIONS_URL: Final = "https://openrouter.ai/api/alpha/decisions"
AUTHORIZATION_HEADER: Final = "Authorization"
KIND_DECISION: Final = "decision"
QUESTION_TYPE: Final = "type"
QUESTION_INSTRUCTIONS: Final = "instructions"
QUESTION_TYPE_YES_NO: Final = "noul"
QUESTION_ID_FORMAT: Final = "d{index}"
# The state holds the query and the documents as data; the question only points at a document, so no
# content is ever read as an instruction.
QUESTION_FORMAT: Final = (
    "Does `documents[{position}]` answer `query`? Answer yes only when the document states the answer."
)
STATE_QUERY: Final = "query"
STATE_DOCUMENTS: Final = "documents"
BODY_MODEL: Final = "model"
BODY_STATE: Final = "state"
BODY_QUESTIONS: Final = "questions"
ANSWERS_FIELD: Final = "answers"
USAGE_FIELD: Final = "usage"
ANSWER_PROBABILITY: Final = "noul"
USAGE_INPUT_TOKENS: Final = "input_tokens"
USAGE_OUTPUT_TOKENS: Final = "output_tokens"
USAGE_COST: Final = "cost"
log = structlog.get_logger(__name__)


def _probability(value: Any) -> float:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
    probability = float(value)
    # A decision model answers a probability; outside [0, 1] the answer is broken, never a score to clamp.
    if not isfinite(probability) or not 0.0 <= probability <= 1.0:
        raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
    return probability


def _http_error(response: httpx.Response) -> AppError:
    status = response.status_code
    # 402 (out of credits) is a refusal on purpose: a retry cannot fix it and a fallback would hide it.
    retryable = (
        status == http.HTTPStatus.REQUEST_TIMEOUT
        or status == HTTP_STATUS_RATE_LIMITED
        or status >= HTTP_STATUS_SERVER_ERROR
    )
    if not retryable:
        return AppError(ErrorCode.LLM_PROVIDER_REJECTED)
    return AppError(ErrorCode.PROVIDER_UNAVAILABLE, retry_after=response.headers.get(RETRY_AFTER_HEADER))


class DecisionReranker:
    """Reranks with a decision model: one yes/no question per document, scored by its probability.

    Several documents share one request (up to `batch_size`), so a 30 candidate search costs one call.
    """

    def __init__(
        self,
        retrying_factory: Callable[[], AsyncRetrying],
        *,
        metrics: RerankRecorder,
        timeout_seconds: float,
        batch_size: int,
        transport: httpx.AsyncBaseTransport | None = None,
    ) -> None:
        self._retrying = retrying_factory
        self._metrics = metrics
        self._timeout_seconds = timeout_seconds
        self._batch_size = batch_size
        self._transport = transport

    @staticmethod
    def _body(model: ModelHandle, query: str, documents: Sequence[str], offset: int) -> dict[str, Any]:
        # Ids are global so scores map back to the caller's indices; the position in the text is local.
        questions = {
            QUESTION_ID_FORMAT.format(index=offset + position): {
                QUESTION_TYPE: QUESTION_TYPE_YES_NO,
                QUESTION_INSTRUCTIONS: QUESTION_FORMAT.format(position=position),
            }
            for position in range(len(documents))
        }
        return {
            BODY_MODEL: model.record.name,
            BODY_STATE: {STATE_QUERY: query, STATE_DOCUMENTS: list(documents)},
            BODY_QUESTIONS: questions,
        }

    async def _post(self, model: ModelHandle, body: dict[str, Any]) -> Any:
        if model.access.api_key is None:
            raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
        async with httpx.AsyncClient(timeout=self._timeout_seconds, transport=self._transport) as client:
            try:
                response = await client.post(
                    DECISIONS_URL,
                    headers={AUTHORIZATION_HEADER: f"Bearer {model.access.api_key.get_secret_value()}"},
                    json=body,
                )
            except httpx.TransportError:
                raise AppError(ErrorCode.PROVIDER_UNAVAILABLE) from None
        if not response.is_success:
            raise _http_error(response)
        try:
            return response.json()
        except ValueError:
            raise AppError(ErrorCode.LLM_PROVIDER_REJECTED) from None

    @staticmethod
    def _scores(payload: Any, model: ModelHandle, count: int, offset: int) -> list[RerankScore]:
        if not isinstance(payload, Mapping):
            raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
        # The provider billed the call even when its answer is unusable, so the price is recorded first.
        usage = payload.get(USAGE_FIELD)
        record_reported_usage(
            model,
            usage,
            input_key=USAGE_INPUT_TOKENS,
            output_key=USAGE_OUTPUT_TOKENS,
            cost_key=USAGE_COST,
            detail=CallDetail(OPERATION_RERANK, units=count),
        )
        answers = payload.get(ANSWERS_FIELD)
        expected = {QUESTION_ID_FORMAT.format(index=offset + position): position for position in range(count)}
        # A missing, extra or unknown answer would score the wrong passage, so the set must match exactly.
        if not isinstance(answers, Mapping) or set(answers) != set(expected):
            raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
        scores = []
        for question_id, position in expected.items():
            answer = answers[question_id]
            if not isinstance(answer, Mapping):
                raise AppError(ErrorCode.LLM_PROVIDER_REJECTED)
            scores.append(RerankScore(offset + position, _probability(answer.get(ANSWER_PROBABILITY))))
        return scores

    async def _call(
        self, model: ModelHandle, query: str, documents: Sequence[str], offset: int
    ) -> list[RerankScore]:
        started = perf_counter()
        outcome = OUTCOME_ERROR
        try:
            payload = await self._post(model, self._body(model, query, documents, offset))
            scores = self._scores(payload, model, len(documents), offset)
            outcome = OUTCOME_SUCCESS
            return scores
        finally:
            duration = perf_counter() - started
            self._metrics.observe_rerank_call(KIND_DECISION, outcome, duration)
            log.info(
                "rerank call completed",
                kind=KIND_DECISION,
                outcome=outcome,
                documents=len(documents),
                request_id=get_contextvars().get("request_id", ""),
                duration_ms=duration * MILLISECONDS_PER_SECOND,
            )

    async def _call_with_retry(
        self, model: ModelHandle, query: str, documents: Sequence[str], offset: int
    ) -> list[RerankScore]:
        async for attempt in self._retrying():
            with attempt:
                return await self._call(model, query, documents, offset)
        raise AssertionError("unreachable: retrying reraises")  # pragma: no cover

    async def rerank(
        self, model: ModelHandle, query: str, documents: Sequence[str], top_n: int
    ) -> list[RerankScore]:
        scores: list[RerankScore] = []
        for offset in range(0, len(documents), self._batch_size):
            batch = documents[offset : offset + self._batch_size]
            scores.extend(await self._call_with_retry(model, query, batch, offset))
        return sorted(scores, key=lambda s: s.score, reverse=True)[:top_n]
