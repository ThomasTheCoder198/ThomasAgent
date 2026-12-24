from collections.abc import Callable, Sequence
from time import perf_counter
from typing import Any, Final, Protocol

import litellm
import structlog
from tenacity import AsyncRetrying

from thomas_ragx.platform.constants import OUTCOME_ERROR, OUTCOME_SUCCESS
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND
from thomas_ragx.providers.litellm_errors import to_app_error
from thomas_ragx.providers.usage import OPERATION_EMBEDDING, CallDetail, record_input_only_usage
from thomas_ragx.registry.model import ModelHandle

RESPONSE_INDEX: Final = "index"
RESPONSE_EMBEDDING: Final = "embedding"
log = structlog.get_logger(__name__)


class Embedder(Protocol):
    async def embed(
        self, model: ModelHandle, texts: Sequence[str], *, dimensions: int | None = None
    ) -> list[list[float]]: ...


class EmbeddingRecorder(Protocol):
    def observe_embedding_call(self, kind: str, outcome: str, duration_seconds: float) -> None: ...


def _ordered_vectors(data: Any, count: int) -> list[list[float]]:
    items = sorted(data, key=lambda item: item[RESPONSE_INDEX])
    if [item[RESPONSE_INDEX] for item in items] != list(range(count)):
        raise AppError(ErrorCode.INGEST_EMBEDDING_MISMATCH)
    return [list(item[RESPONSE_EMBEDDING]) for item in items]


class LiteLLMEmbedder:
    """Call the module attribute so OpenInference sees every embedding request."""

    def __init__(self, retrying_factory: Callable[[], AsyncRetrying], *, metrics: EmbeddingRecorder) -> None:
        self._retrying = retrying_factory
        self._metrics = metrics

    async def _call(
        self, model: ModelHandle, texts: Sequence[str], dimensions: int | None
    ) -> list[list[float]]:
        started = perf_counter()
        outcome = OUTCOME_ERROR
        error_code = ""
        billed = False
        usage: Any = None
        # Only a KB that asked for a reduced size sends `dimensions`; some providers reject the parameter.
        extra = {} if dimensions is None else {"dimensions": dimensions}
        try:
            response = await litellm.aembedding(
                model=model.litellm_model,
                input=list(texts),
                api_key=model.access.api_key.get_secret_value() if model.access.api_key else None,
                api_base=model.access.base_url or None,
                **extra,
            )
            # From here the provider has billed the call, whether or not ragx accepts the answer.
            billed = True
            usage = getattr(response, "usage", None)
            vectors = _ordered_vectors(response.data, len(texts))
        except Exception as exc:
            failure = to_app_error(exc)
            error_code = failure.code.value
            raise failure from None
        else:
            outcome = OUTCOME_SUCCESS
            return vectors
        finally:
            duration = perf_counter() - started
            attributes = {"kind": model.access.kind.value, "outcome": outcome}
            if billed:
                record_input_only_usage(
                    model,
                    usage,
                    CallDetail(
                        OPERATION_EMBEDDING,
                        outcome,
                        error_code,
                        round(duration * MILLISECONDS_PER_SECOND),
                        units=len(texts),
                    ),
                )
            self._metrics.observe_embedding_call(model.access.kind.value, outcome, duration)
            log.info(
                "embedding call completed",
                **attributes,
                duration_ms=round(duration * MILLISECONDS_PER_SECOND),
            )

    async def embed(
        self, model: ModelHandle, texts: Sequence[str], *, dimensions: int | None = None
    ) -> list[list[float]]:
        async for attempt in self._retrying():
            with attempt:
                return await self._call(model, texts, dimensions)
        raise AssertionError("unreachable: retrying reraises")  # pragma: no cover
