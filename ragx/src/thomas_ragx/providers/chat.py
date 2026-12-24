from collections.abc import Callable
from time import perf_counter
from typing import Any, Final, Protocol

import litellm
import structlog
from tenacity import AsyncRetrying

from thomas_ragx.platform.constants import OUTCOME_ERROR, OUTCOME_SUCCESS
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND
from thomas_ragx.providers.litellm_errors import to_app_error
from thomas_ragx.providers.usage import OPERATION_CHAT, CallDetail, record_reported_usage
from thomas_ragx.registry.model import ModelHandle

ROLE_USER: Final = "user"
USAGE_INPUT_TOKENS: Final = "prompt_tokens"
USAGE_OUTPUT_TOKENS: Final = "completion_tokens"
USAGE_COST: Final = "cost"
log = structlog.get_logger(__name__)


class ChatModel(Protocol):
    async def complete(self, model: ModelHandle, prompt: str, max_tokens: int) -> str: ...


class ChatRecorder(Protocol):
    def observe_chat_call(self, kind: str, outcome: str, duration_seconds: float) -> None: ...


def _usage_mapping(usage: Any) -> dict[str, Any] | None:
    """LiteLLM's usage is an object; the shared recorder reads mappings, and None means "not reported"."""
    if usage is None:
        return None
    return {key: getattr(usage, key, None) for key in (USAGE_INPUT_TOKENS, USAGE_OUTPUT_TOKENS, USAGE_COST)}


class LiteLLMChat:
    def __init__(self, retrying_factory: Callable[[], AsyncRetrying], *, metrics: ChatRecorder) -> None:
        self._retrying = retrying_factory
        self._metrics = metrics

    async def _call(self, model: ModelHandle, prompt: str, max_tokens: int) -> str:
        started = perf_counter()
        outcome = OUTCOME_ERROR
        error_code = ""
        billed = False
        usage: Any = None
        try:
            response = await litellm.acompletion(
                model=model.litellm_model,
                messages=[{"role": ROLE_USER, "content": prompt}],
                max_tokens=max_tokens,
                api_key=model.access.api_key.get_secret_value() if model.access.api_key else None,
                api_base=model.access.base_url or None,
            )
            billed = True
            usage = getattr(response, "usage", None)
            text = str(response.choices[0].message.content or "").strip()
        except Exception as exc:
            failure = to_app_error(exc)
            error_code = failure.code.value
            raise failure from None
        else:
            outcome = OUTCOME_SUCCESS
            return text
        finally:
            duration = perf_counter() - started
            if billed:
                record_reported_usage(
                    model,
                    _usage_mapping(usage),
                    input_key=USAGE_INPUT_TOKENS,
                    output_key=USAGE_OUTPUT_TOKENS,
                    cost_key=USAGE_COST,
                    detail=CallDetail(
                        OPERATION_CHAT, outcome, error_code, round(duration * MILLISECONDS_PER_SECOND)
                    ),
                )
            self._metrics.observe_chat_call(model.access.kind.value, outcome, duration)
            log.info(
                "chat call completed",
                kind=model.access.kind.value,
                outcome=outcome,
                duration_ms=round(duration * MILLISECONDS_PER_SECOND),
            )

    async def complete(self, model: ModelHandle, prompt: str, max_tokens: int) -> str:
        async for attempt in self._retrying():
            with attempt:
                return await self._call(model, prompt, max_tokens)
        raise AssertionError("unreachable: retrying reraises")  # pragma: no cover
