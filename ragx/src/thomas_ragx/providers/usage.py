from collections.abc import Iterator, Mapping
from contextlib import contextmanager
from contextvars import ContextVar
from dataclasses import dataclass
from typing import Any

from thomas_ragx.registry.model import ModelHandle


@dataclass(frozen=True)
class ProviderUsage:
    """What one provider call reported; `None` means the provider did not say, which is not zero."""

    model: ModelHandle
    cost: float | None
    input_tokens: int | None
    output_tokens: int | None


_sink: ContextVar[list[ProviderUsage] | None] = ContextVar("provider_usage_sink", default=None)


@contextmanager
def collect_usage() -> Iterator[list[ProviderUsage]]:
    """The eval prices a run's provider calls from this sink; the API opens none, so it records nothing."""
    calls: list[ProviderUsage] = []
    token = _sink.set(calls)
    try:
        yield calls
    finally:
        _sink.reset(token)


def record_usage(
    model: ModelHandle, *, cost: float | None, input_tokens: int | None, output_tokens: int | None
) -> None:
    calls = _sink.get()
    if calls is not None:
        calls.append(ProviderUsage(model, cost, input_tokens, output_tokens))


def _number(value: Any) -> float | None:
    return float(value) if isinstance(value, (int, float)) and not isinstance(value, bool) else None


def _count(value: Any) -> int | None:
    return value if isinstance(value, int) and not isinstance(value, bool) else None


def record_input_only_usage(model: ModelHandle, usage: Any) -> None:
    """Embedding and rerank calls have no output side: a reported input count means zero output tokens."""

    def read(key: str) -> Any:
        return usage.get(key) if isinstance(usage, Mapping) else getattr(usage, key, None)

    input_tokens = _count(read("prompt_tokens"))
    record_usage(
        model,
        cost=_number(read("cost")),
        input_tokens=input_tokens,
        output_tokens=None if input_tokens is None else 0,
    )
