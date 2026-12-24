from collections.abc import Iterator, Mapping
from contextlib import contextmanager
from contextvars import ContextVar
from dataclasses import dataclass
from typing import Any, Final

from thomas_ragx.platform.constants import OUTCOME_SUCCESS
from thomas_ragx.registry.model import ModelHandle

OPERATION_EMBEDDING: Final = "embedding"
OPERATION_RERANK: Final = "rerank"
OPERATION_VISION: Final = "vision"
OPERATION_CHAT: Final = "chat"
OPERATION_PARSE: Final = "parse"
# The field names of a LiteLLM usage object.
USAGE_PROMPT_TOKENS: Final = "prompt_tokens"
USAGE_COMPLETION_TOKENS: Final = "completion_tokens"
USAGE_COST: Final = "cost"


@dataclass(frozen=True)
class CallDetail:
    """What the ledger needs beyond price and tokens. `operation=None` marks a record made by a caller that
    predates the ledger (the eval's unit tests); such a record is priced in memory but never persisted."""

    operation: str | None = None
    outcome: str = OUTCOME_SUCCESS
    error_code: str = ""
    duration_ms: int = 0
    units: int | None = None


NO_DETAIL: Final = CallDetail()


@dataclass(frozen=True)
class ProviderUsage:
    """What one provider call reported; `None` means the provider did not say, which is not zero.

    `model` is None only for a vendor that is not a registry model (Datalab); `provider_kind` and
    `model_name` then carry its identity."""

    model: ModelHandle | None
    cost: float | None
    input_tokens: int | None
    output_tokens: int | None
    detail: CallDetail = NO_DETAIL
    provider_kind: str | None = None
    model_name: str | None = None


_sink: ContextVar[list[ProviderUsage] | None] = ContextVar("provider_usage_sink", default=None)


@contextmanager
def collect_usage() -> Iterator[list[ProviderUsage]]:
    """Open a sink for one run's provider calls. The eval prices a run from it directly; the API and the
    worker open it through `UsageScope`, which also persists what was collected."""
    calls: list[ProviderUsage] = []
    token = _sink.set(calls)
    try:
        yield calls
    finally:
        _sink.reset(token)


def record_usage(
    model: ModelHandle,
    *,
    cost: float | None,
    input_tokens: int | None,
    output_tokens: int | None,
    detail: CallDetail = NO_DETAIL,
) -> None:
    calls = _sink.get()
    if calls is not None:
        calls.append(ProviderUsage(model, cost, input_tokens, output_tokens, detail))


def record_vendor_usage(
    *, provider_kind: str, model_name: str, cost: float | None, detail: CallDetail
) -> None:
    """A billed call to a vendor that has no registry model (Datalab parsing)."""
    calls = _sink.get()
    if calls is not None:
        calls.append(
            ProviderUsage(None, cost, None, None, detail, provider_kind=provider_kind, model_name=model_name)
        )


def _number(value: Any) -> float | None:
    return float(value) if isinstance(value, (int, float)) and not isinstance(value, bool) else None


def _count(value: Any) -> int | None:
    return value if isinstance(value, int) and not isinstance(value, bool) else None


def record_reported_usage(
    model: ModelHandle,
    usage: Any,
    *,
    input_key: str,
    output_key: str,
    cost_key: str,
    detail: CallDetail = NO_DETAIL,
) -> None:
    """For providers that name their counts differently; a field the provider left out stays `None`."""
    if not isinstance(usage, Mapping):
        record_usage(model, cost=None, input_tokens=None, output_tokens=None, detail=detail)
        return
    record_usage(
        model,
        cost=_number(usage.get(cost_key)),
        input_tokens=_count(usage.get(input_key)),
        output_tokens=_count(usage.get(output_key)),
        detail=detail,
    )


def record_completion_usage(model: ModelHandle, usage: Any, detail: CallDetail) -> None:
    """The usage object of a LiteLLM chat completion; None means the provider did not report it."""
    keys = (USAGE_PROMPT_TOKENS, USAGE_COMPLETION_TOKENS, USAGE_COST)
    record_reported_usage(
        model,
        None if usage is None else {key: getattr(usage, key, None) for key in keys},
        input_key=USAGE_PROMPT_TOKENS,
        output_key=USAGE_COMPLETION_TOKENS,
        cost_key=USAGE_COST,
        detail=detail,
    )


def record_input_only_usage(model: ModelHandle, usage: Any, detail: CallDetail = NO_DETAIL) -> None:
    """Embedding and rerank calls have no output side: a reported input count means zero output tokens."""

    def read(key: str) -> Any:
        return usage.get(key) if isinstance(usage, Mapping) else getattr(usage, key, None)

    input_tokens = _count(read(USAGE_PROMPT_TOKENS))
    record_usage(
        model,
        cost=_number(read(USAGE_COST)),
        input_tokens=input_tokens,
        output_tokens=None if input_tokens is None else 0,
        detail=detail,
    )


META_TOKENS: Final = "tokens"
META_BILLED_UNITS: Final = "billed_units"
META_INPUT_TOKENS: Final = "input_tokens"
META_TOTAL_TOKENS: Final = "total_tokens"


def rerank_meta_usage(meta: Any) -> dict[str, int] | None:
    """LiteLLM's rerank response has no cost field, only billed counts: the tokens when the provider says so.

    A `search_units` count (Cohere) is not a token count, so it is ignored rather than guessed into one."""
    if not isinstance(meta, Mapping):
        return None
    for section, key in ((META_TOKENS, META_INPUT_TOKENS), (META_BILLED_UNITS, META_TOTAL_TOKENS)):
        part = meta.get(section)
        value = part.get(key) if isinstance(part, Mapping) else None
        if isinstance(value, int) and not isinstance(value, bool):
            return {USAGE_PROMPT_TOKENS: value}
    return None
