from collections.abc import Iterable, Sequence
from typing import Final

from thomas_ragx.eval.golden import GoldenItem
from thomas_ragx.eval.report import ItemOutcome

Metric = dict[str, float | int]

THIN_SLICE_ITEMS: Final = (
    5  # the CLI marks a slice below this size `thin`; the gate minimum is eval_min_slice_items
)


def _keys(item: GoldenItem) -> Iterable[str]:
    yield f"category:{item.category}"
    yield f"lang:{item.lang}"
    yield f"style:{item.style}"
    if item.format is not None:
        yield f"format:{item.format}"
    if item.subtype is not None:
        yield f"subtype:{item.subtype}"


def slice_ids(items: Sequence[GoldenItem]) -> dict[str, list[str]]:
    """Ids of every set item with the attribute; set-derived, so two reports of one set hold equal lists."""
    found: dict[str, list[str]] = {}
    for item in items:
        for key in _keys(item):
            found.setdefault(key, []).append(item.id)
    return {key: sorted(ids) for key, ids in sorted(found.items())}


def by_slice(outcomes: Sequence[ItemOutcome], items: Sequence[GoldenItem]) -> dict[str, dict[str, Metric]]:
    """Mean per-item score of every metric inside each slice that has at least one scored item."""
    by_id = {item.id: item for item in items}
    collected: dict[str, dict[str, list[float]]] = {}
    for outcome in outcomes:
        for key in _keys(by_id[outcome.id]):
            for name, score in outcome.scores.items():
                collected.setdefault(key, {}).setdefault(name, []).append(score)
    return {
        key: {name: {"value": sum(v) / len(v), "n": len(v)} for name, v in metrics.items()}
        for key, metrics in sorted(collected.items())
    }
