import math
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Final, Literal

SOURCE_PROVIDER: Final = "provider"
SOURCE_PRICE: Final = "price"
SOURCE_UNPRICED: Final = "unpriced"


@dataclass(frozen=True)
class ModelPrice:
    """The ragx registry price in USD per token (OpenRouter listing units)."""

    input_usd_per_token: float
    output_usd_per_token: float


@dataclass(frozen=True)
class CallCost:
    usd: float | None
    source: Literal["provider", "price", "unpriced"]


def price_call(
    *,
    provider_usd: float | None,
    input_tokens: int | None,
    output_tokens: int | None,
    price: ModelPrice | None,
) -> CallCost:
    """Provider `usage.cost` first, then registry price x known tokens, like the core ledger (R22)."""
    if provider_usd is not None and math.isfinite(provider_usd) and provider_usd >= 0:
        return CallCost(provider_usd, SOURCE_PROVIDER)
    if price is not None and input_tokens is not None and output_tokens is not None:
        usd = input_tokens * price.input_usd_per_token + output_tokens * price.output_usd_per_token
        return CallCost(usd, SOURCE_PRICE)
    # A missing count is not zero: guessing it would hide a price the gate must refuse to compare.
    return CallCost(None, SOURCE_UNPRICED)


def retrieval_cost(calls: Sequence[CallCost], *, scored: int) -> dict[str, object]:
    if scored <= 0:
        raise ValueError("retrieval cost needs scored items")
    priced = [c for c in calls if c.usd is not None]
    return {
        "perRunUsd": sum(c.usd for c in priced if c.usd is not None) / scored,
        "unpricedCalls": len(calls) - len(priced),
        "priced": {
            SOURCE_PROVIDER: sum(c.source == SOURCE_PROVIDER for c in priced),
            SOURCE_PRICE: sum(c.source == SOURCE_PRICE for c in priced),
        },
    }
