"""View data for the Roles page combobox: capable models, assigned first, with compact facts.

Each option's facts are rendered here, in the page language, so the browser script only filters and shows."""

from collections.abc import Callable
from dataclasses import dataclass
from decimal import Decimal
from typing import Final

from thomas_ragx.registry.model import ModelRecord

TOKENS_PER_PRICE_UNIT: Final = 1_000_000
THOUSAND: Final = 1000
# Four places keep a cheap embedding model ($0.02 per 1M) readable without printing float noise.
PRICE_PLACES: Final = Decimal("0.0001")
FACT_SEPARATOR: Final = " · "


@dataclass(frozen=True)
class RoleOption:
    model: ModelRecord
    facts: str
    free: bool
    selected: bool


def _compact_tokens(count: int) -> str:
    if count < THOUSAND:
        return str(count)
    return f"{round(count / THOUSAND, 1):g}k"


def _price(per_token: Decimal) -> str:
    text = f"{(per_token * TOKENS_PER_PRICE_UNIT).quantize(PRICE_PLACES):f}"
    return "$" + (text.rstrip("0").rstrip(".") if "." in text else text)


def is_free(model: ModelRecord) -> bool:
    """Free only when the provider states both prices and both are zero; unknown is not free."""
    return model.input_cost_per_token == 0 and model.output_cost_per_token == 0


def _facts(model: ModelRecord, t: Callable[[str], str]) -> str:
    parts: list[str] = []
    if model.context_window:
        parts.append(f"{_compact_tokens(model.context_window)} {t('models.context_tokens')}")
    prices = []
    if not is_free(model):
        if model.input_cost_per_token is not None:
            prices.append(f"{_price(model.input_cost_per_token)} {t('roles.price_in')}")
        if model.output_cost_per_token is not None:
            prices.append(f"{_price(model.output_cost_per_token)} {t('roles.price_out')}")
    if prices:
        parts.append(f"{FACT_SEPARATOR.join(prices)} {t('roles.price_per_million')}")
    return FACT_SEPARATOR.join(parts)


def role_options(
    candidates: list[ModelRecord],
    assigned: ModelRecord | None,
    t: Callable[[str], str],
    chosen: str | None = None,
) -> list[RoleOption]:
    """`chosen` is the model id a failed submit asked for; it keeps the selection across the re-render."""
    ordered = sorted(candidates, key=lambda m: (assigned is None or m.id != assigned.id, m.name.casefold()))
    selected_id = chosen if chosen is not None else (str(assigned.id) if assigned else "")
    return [RoleOption(m, _facts(m, t), is_free(m), str(m.id) == selected_id) for m in ordered]
