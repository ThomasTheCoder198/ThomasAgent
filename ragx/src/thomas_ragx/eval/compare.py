import math
import random
from collections.abc import Mapping, Sequence
from dataclasses import dataclass, field
from typing import Any, Final

DROP_RELATIVE: Final = 0.02
GATE_TOLERANCE: Final = 1e-9
IMPROVE_QUALITY: Final = 0.01
IMPROVE_RELATIVE: Final = 0.10
WORSEN_RELATIVE: Final = 0.10
INCONCLUSIVE_FLOOR: Final = -0.05
MIN_ITEMS: Final = 20
CI_LOWER: Final = 0.025
CI_UPPER: Final = 0.975
DEFAULT_MIN_SLICE_ITEMS: Final = 10  # mirrors config `eval_min_slice_items` (the CLI passes the config value)
SKIPPED_KEY: Final = "skipped"  # the e2e report's list of ids it did not score (core model.Report.SkippedIDs)
DEFAULT_MAX_DROPPED_SHARE: Final = (
    0.02  # mirrors config `eval_max_dropped_share` (the CLI passes the config value)
)
SLICE_KINDS_GATED: Final = frozenset(
    {"category", "lang", "format", "subtype"}
)  # `style:*` is reported, never gated (R20)
MEASURE_UNITS: Final = {
    "parseCostUsdPerPage": "usd/page",
    "ingestSecondsPerPage": "s/page",
    "vectorStorageBytesPerChunk": "bytes/chunk",
}
COST_NAME: Final = "cost.perRunUsd"
P95_NAME: Final = "latencyMs.p95"
COST_IMPROVE_NAMES: Final = frozenset({COST_NAME, P95_NAME})
RECALL_KS: Final = (5, 8)
METRIC_RECALL: Final = "recall@{k}"
METRIC_MRR: Final = "mrr"
METRIC_LOCATOR: Final = "locatorAccuracy"
METRIC_NO_EVIDENCE: Final = "noEvidenceRate"
RETRIEVAL_METRICS: Final = frozenset(
    {*(METRIC_RECALL.format(k=k) for k in RECALL_KS), METRIC_MRR, METRIC_LOCATOR, METRIC_NO_EVIDENCE}
)
E2E_METRICS: Final = RETRIEVAL_METRICS | frozenset(
    {"faithfulness", "citationPrecision", "answerRelevance", "answerCorrectness", "routerFastPrecision"}
)
SET_LEVEL_METRICS: Final = frozenset(
    {"routerFastPrecision"}
)  # gated by value, never id-paired or bootstrapped
REPORT_SCHEMA: Final = "m6-report/1"
KIND_RETRIEVAL: Final = "retrieval"
KIND_E2E: Final = "e2e"
METRICS_BY_KIND: Final = {KIND_RETRIEVAL: RETRIEVAL_METRICS, KIND_E2E: E2E_METRICS}
SLICE_SEPARATOR: Final = ":"
FIRST_DIFFERENCES: Final = 5
STATUS_OK: Final = "ok"
STATUS_DROPPED: Final = "dropped"
STATUS_IMPROVED: Final = "improved"
STATUS_INCONCLUSIVE: Final = "inconclusive"
STATUS_WORSE: Final = "worse"
EXIT_ACCEPTED, EXIT_REJECTED, EXIT_INCONCLUSIVE, EXIT_GATE_ERROR = 0, 1, 2, 3


class GateError(ValueError):
    """The two reports cannot be compared; the CLI prints it and exits 3 (never a pass)."""


def falls_below(before: float, after: float) -> bool:
    """The relative 2 % rule (C1)."""
    return after < before * (1.0 - DROP_RELATIVE) - GATE_TOLERANCE


def zero_drop_violated(before: float, after: float) -> bool:
    """The stricter comparator rule (6.3-2)."""
    return after < before - GATE_TOLERANCE


def change_rate(before: float, after: float) -> float:
    if before == 0.0:
        return 0.0 if after == 0.0 else float("inf")
    return (after - before) / before


def improves_relative(before: float, after: float) -> bool:
    """Cost, latency, storage: -10 % relative (C8)."""
    return change_rate(before, after) <= -IMPROVE_RELATIVE + GATE_TOLERANCE


def improves_quality(before: float, after: float) -> bool:
    """A 0-1 metric, global or slice: +0.01 absolute (C8)."""
    return after - before >= IMPROVE_QUALITY - GATE_TOLERANCE


def worsens_relative(before: float, after: float) -> bool:
    return change_rate(before, after) > WORSEN_RELATIVE + GATE_TOLERANCE


def parse_improve(name: str) -> tuple[str, str | None]:
    """`recall@5@subtype:figure` -> (`recall@5`, `subtype:figure`): the slice follows the last `@`."""
    head, sep, tail = name.rpartition("@")
    is_slice = sep and SLICE_SEPARATOR in tail and tail.split(SLICE_SEPARATOR, 1)[0].isalpha()
    return (head, tail) if is_slice else (name, None)


@dataclass
class GateResult:
    reasons: list[str] = field(default_factory=list)
    violations: list[str] = field(default_factory=list)
    inconclusive: list[str] = field(default_factory=list)
    metrics: dict[str, dict[str, Any]] = field(default_factory=dict)
    status: dict[str, str] = field(default_factory=dict)
    measures: dict[str, dict[str, Any]] = field(default_factory=dict)
    slices: dict[str, dict[str, Any]] = field(default_factory=dict)
    skipped_slices: list[dict[str, Any]] = field(default_factory=list)
    cost: dict[str, Any] = field(default_factory=dict)
    latency_p95: dict[str, Any] = field(default_factory=dict)
    guard: bool = False
    dropped_ids: list[str] = field(default_factory=list)
    dropped_share: float = 0.0

    @property
    def accepted(self) -> bool:
        return not self.violations and not self.inconclusive and (self.guard or bool(self.reasons))

    @property
    def exit_code(self) -> int:
        if self.violations:
            return EXIT_REJECTED
        if self.inconclusive:
            return EXIT_INCONCLUSIVE
        return EXIT_ACCEPTED if self.accepted else EXIT_REJECTED

    def to_json(self) -> dict[str, Any]:
        return {
            "accepted": self.accepted,
            "exitCode": self.exit_code,
            "reasons": self.reasons,
            "violations": self.violations,
            "inconclusive": self.inconclusive,
            "metrics": self.metrics,
            "measures": self.measures,
            "slices": self.slices,
            "skippedSlices": self.skipped_slices,
            "cost": self.cost,
            "latencyP95": self.latency_p95,
            "droppedIds": self.dropped_ids,
            "droppedShare": self.dropped_share,
        }


@dataclass(frozen=True)
class _Pair:
    """Both reports' per-item scores of one metric, over the same ids."""

    before: dict[str, float]
    after: dict[str, float]

    def mean(self, ids: Sequence[str] | None = None) -> tuple[float, float]:
        chosen = sorted(self.before) if ids is None else list(ids)
        n = len(chosen)
        return sum(self.before[i] for i in chosen) / n, sum(self.after[i] for i in chosen) / n


def _paired_ci(
    before: list[float], after: list[float], samples: int, rng: random.Random
) -> tuple[float, float]:
    n = len(before)
    diffs = [a - b for a, b in zip(after, before, strict=True)]
    deltas = sorted(sum(rng.choices(diffs, k=n)) / n for _ in range(samples))
    return deltas[int(CI_LOWER * samples)], deltas[int(CI_UPPER * samples) - 1]


def _finite(value: Any) -> bool:
    return isinstance(value, (int, float)) and not isinstance(value, bool) and math.isfinite(value)


def _scores(report: Mapping[str, Any], side: str, name: str) -> dict[str, float]:
    found: dict[str, float] = {}
    for entry in report["metrics"][name].get("perItem") or []:
        if entry["id"] in found:
            raise GateError(f"{side} report: metric {name} lists id {entry['id']} twice")
        score = entry["score"]
        if not _finite(score) or not 0 <= score <= 1:
            raise GateError(f"{side} report: metric {name} has an invalid score for id {entry['id']}")
        found[entry["id"]] = float(score)
    return found


def _check_envelope(before: Mapping[str, Any], after: Mapping[str, Any]) -> frozenset[str]:
    for side, report in (("before", before), ("after", after)):
        if report.get("schema") != REPORT_SCHEMA:
            raise GateError(f"{side} report: schema must be {REPORT_SCHEMA}")
    if before.get("kind") != after.get("kind") or before.get("kind") not in METRICS_BY_KIND:
        raise GateError(f"kind differs or is unknown: {before.get('kind')!r} vs {after.get('kind')!r}")
    if not isinstance(before.get("setSha256"), str) or not before["setSha256"]:
        raise GateError("before report lacks setSha256")
    if before["setSha256"] != after.get("setSha256"):
        raise GateError("setSha256 differs: the reports score different frozen sets")
    required = METRICS_BY_KIND[before["kind"]]
    for side, report in (("before", before), ("after", after)):
        for name in sorted(required):
            if name not in (report.get("metrics") or {}):
                raise GateError(f"{side} report lacks required metric {name}")
    return required


def _check_cost(before: Mapping[str, Any], after: Mapping[str, Any]) -> None:
    for side, report in (("before", before), ("after", after)):
        cost = report.get("cost") or {}
        if not _finite(cost.get("perRunUsd")) or cost["perRunUsd"] < 0:
            raise GateError(f"{side} report: cost.perRunUsd is missing or not a finite number")
        if cost.get("unpricedCalls") != 0:
            raise GateError(
                f"{side} report: cost has {cost.get('unpricedCalls')!r} unpriced calls; price them first"
            )
        if not _finite((report.get("latencyMs") or {}).get("p95")):
            raise GateError(f"{side} report: latencyMs.p95 is missing")


def _scored_ids(report: Mapping[str, Any], required: frozenset[str]) -> set[str]:
    """Every id the report scored on any per-item metric."""
    found: set[str] = set()
    for name in required - SET_LEVEL_METRICS:
        found.update(entry["id"] for entry in report["metrics"][name].get("perItem") or [])
    return found


def _dropped(
    before: Mapping[str, Any], after: Mapping[str, Any], required: frozenset[str], max_share: float
) -> tuple[list[str], float]:
    """Ids not scored by both reports (a provider failure or a degraded answer skipped them) and their share.

    The universe is every id either report scored or lists as `skipped` (e2e only; retrieval leaves A3 out
    by design and lists none), so an id skipped by both runs is dropped too, never silently gone. The share
    is per report pair rather than per metric or slice, so one id cannot refuse a small slice by itself;
    the limit is `eval_max_dropped_share`.
    """
    left, right = _scored_ids(before, required), _scored_ids(after, required)
    union = left | right | set(before.get(SKIPPED_KEY) or []) | set(after.get(SKIPPED_KEY) or [])
    dropped = sorted(union - (left & right))
    if not left & right:
        raise GateError("the reports have no scored id in common")
    share = len(dropped) / len(union)
    if share > max_share:
        raise GateError(
            f"{len(dropped)} of {len(union)} scored ids ({share:.1%}) were scored by one report only, over "
            f"eval_max_dropped_share {max_share:.1%}; e.g. {dropped[:FIRST_DIFFERENCES]}"
        )
    return dropped, share


def _pair_metric(
    before: Mapping[str, Any], after: Mapping[str, Any], name: str, dropped: frozenset[str]
) -> _Pair:
    """Both scores of the ids both reports scored.

    An id that one report scores for this metric and the other does not, without being a dropped id, means the
    set-derived applicability changed: a gate error, never a silent shrink.
    """
    left, right = _scores(before, "before", name), _scores(after, "after", name)
    unexplained = sorted((left.keys() ^ right.keys()) - dropped)
    if unexplained:
        raise GateError(
            f"metric {name}: ids applicable in one report only, e.g. {unexplained[:FIRST_DIFFERENCES]}"
        )
    common = left.keys() & right.keys()
    return _Pair({i: left[i] for i in common}, {i: right[i] for i in common})


def _slice_ids(report: Mapping[str, Any], side: str) -> dict[str, list[str]]:
    ids = report.get("sliceIds")
    if not isinstance(ids, dict):
        raise GateError(f"{side} report lacks sliceIds")
    return ids


def _gated_slices(before: Mapping[str, Any], after: Mapping[str, Any]) -> dict[str, list[str]]:
    left, right = _slice_ids(before, "before"), _slice_ids(after, "after")
    found = {}
    for name in sorted(left.keys() | right.keys()):
        if name.split(SLICE_SEPARATOR, 1)[0] not in SLICE_KINDS_GATED:
            continue
        if left.get(name) != right.get(name):
            raise GateError(f"sliceIds of {name} differ between the reports")
        found[name] = list(left[name])
    return found


def _applicable(pair: _Pair, ids: Sequence[str]) -> list[str]:
    return sorted(set(ids) & pair.before.keys())


def _slice_gate(
    result: GateResult, pairs: Mapping[str, _Pair], gated: Mapping[str, list[str]], min_slice_items: int
) -> None:
    for slice_name, ids in gated.items():
        for metric, pair in pairs.items():
            applicable = _applicable(pair, ids)
            if len(applicable) < min_slice_items:
                result.skipped_slices.append(
                    {
                        "slice": slice_name,
                        "metric": metric,
                        "n": len(applicable),
                        "minSliceItems": min_slice_items,
                    }
                )
                continue
            first, second = pair.mean(applicable)
            dropped = falls_below(first, second)
            key = f"{metric}@{slice_name}"
            result.slices[key] = {
                "before": first,
                "after": second,
                "n": len(applicable),
                "status": STATUS_DROPPED if dropped else STATUS_OK,
            }
            if dropped:
                result.violations.append(f"{key} fell from {first:.4f} to {second:.4f}")


def _zero_drop(
    result: GateResult,
    before: Mapping[str, Any],
    after: Mapping[str, Any],
    pairs: Mapping[str, _Pair],
    gated: Mapping[str, list[str]],
    zero_drop: Sequence[str],
) -> None:
    for name in zero_drop:
        metric, slice_name = parse_improve(name)
        if slice_name is None:
            if metric not in pairs and metric not in SET_LEVEL_METRICS:
                raise GateError(f"zero-drop names unknown metric {name}")
            first, second = _stat(before, after, pairs, metric)
        else:
            if metric not in pairs or slice_name not in gated:
                raise GateError(f"zero-drop {name}: slice {slice_name} must hold {metric} in both reports")
            applicable = _applicable(pairs[metric], gated[slice_name])
            if not applicable:
                raise GateError(f"zero-drop {name}: slice {slice_name} has no applicable ids")
            first, second = pairs[metric].mean(applicable)
        if zero_drop_violated(first, second):
            result.violations.append(f"{name} fell from {first:.4f} to {second:.4f} (zero-drop)")


def _stat(
    before: Mapping[str, Any], after: Mapping[str, Any], pairs: Mapping[str, _Pair], name: str
) -> tuple[float, float]:
    if name in pairs:
        return pairs[name].mean()
    return float(before["metrics"][name]["value"]), float(after["metrics"][name]["value"])


def _quality(
    result: GateResult,
    before: Mapping[str, Any],
    after: Mapping[str, Any],
    required: frozenset[str],
    samples: int,
    seed: int,
    dropped: frozenset[str],
) -> dict[str, _Pair]:
    rng = random.Random(seed)  # noqa: S311 - a reproducible bootstrap, not a secret
    pairs: dict[str, _Pair] = {}
    for name in sorted(required):
        if name in SET_LEVEL_METRICS:
            values = [before["metrics"][name].get("value"), after["metrics"][name].get("value")]
            if any(not _finite(value) or not 0 <= value <= 1 for value in values):
                raise GateError(f"metric {name} has an invalid set-level score")
            first, second = float(values[0]), float(values[1])
            status = (
                STATUS_DROPPED
                if falls_below(first, second)
                else STATUS_IMPROVED
                if improves_quality(first, second)
                else STATUS_OK
            )
            result.metrics[name] = {
                "before": first,
                "after": second,
                "delta": second - first,
                "ci": None,
                "n": after["metrics"][name].get("n"),
                "status": status,
            }
        else:
            pair = pairs[name] = _pair_metric(before, after, name, dropped)
            if not pair.before:
                raise GateError(f"metric {name} has no scored item in either report")
            ids = sorted(pair.before)
            first, second = pair.mean()
            ci = _paired_ci([pair.before[i] for i in ids], [pair.after[i] for i in ids], samples, rng)
            if falls_below(first, second):
                status = STATUS_DROPPED
            elif ci[0] < INCONCLUSIVE_FLOOR or len(ids) < MIN_ITEMS:
                status = STATUS_INCONCLUSIVE
            elif improves_quality(first, second):
                status = STATUS_IMPROVED
            else:
                status = STATUS_OK
            result.metrics[name] = {
                "before": first,
                "after": second,
                "delta": second - first,
                "ci": list(ci),
                "n": len(ids),
                "status": status,
            }
        result.status[name] = status
        if status == STATUS_DROPPED:
            result.violations.append(f"{name} fell from {first:.4f} to {second:.4f}")
        elif status == STATUS_INCONCLUSIVE:
            result.inconclusive.append(name)
    return pairs


def _measures(
    result: GateResult, before: Mapping[str, Any], after: Mapping[str, Any], named: frozenset[str]
) -> None:
    """`unpriced` is checked only for a measure the gate names (`--improve`).

    A measure nobody asked about is compared on the entries that were priced, so one unpriced file in the
    baseline cannot block every later gate.
    """
    left, right = before.get("measures") or {}, after.get("measures") or {}
    for name, unit in MEASURE_UNITS.items():
        if name not in left and name not in right:
            continue
        for side, measures in (("before", left), ("after", right)):
            entry = measures.get(name)
            if entry is None:
                raise GateError(f"measure {name} is missing from the {side} report")
            if not _finite(entry.get("value")) or entry["value"] < 0:
                raise GateError(f"measure {name} has no finite value in the {side} report")
            if entry.get("unit") != unit:
                raise GateError(
                    f"measure {name} unit in the {side} report is {entry.get('unit')!r}, not {unit!r}"
                )
            if name in named and entry.get("unpriced") != 0:
                raise GateError(f"measure {name} has unpriced entries in the {side} report")
        if left[name].get("ids") != right[name].get("ids"):
            raise GateError(f"measure {name} was taken over different document ids")
        first, second = float(left[name]["value"]), float(right[name]["value"])
        rate = change_rate(first, second)
        status = (
            STATUS_WORSE
            if worsens_relative(first, second)
            else (STATUS_IMPROVED if improves_relative(first, second) else STATUS_OK)
        )
        result.measures[name] = {
            "before": first,
            "after": second,
            "unit": unit,
            "changeRate": rate,
            "status": status,
        }
        if status == STATUS_WORSE:
            result.violations.append(f"{name} worsened by {rate:+.1%}")


def _relative(
    result: GateResult, before: Mapping[str, Any], after: Mapping[str, Any]
) -> dict[str, tuple[float, float]]:
    found = {
        COST_NAME: (float(before["cost"]["perRunUsd"]), float(after["cost"]["perRunUsd"])),
        P95_NAME: (float(before["latencyMs"]["p95"]), float(after["latencyMs"]["p95"])),
    }
    for name, (first, second) in found.items():
        rate = change_rate(first, second)
        entry = {"before": first, "after": second, "changeRate": rate}
        if name == COST_NAME:
            result.cost = entry
        else:
            result.latency_p95 = entry
        if worsens_relative(first, second):
            result.violations.append(f"{name} worsened by {rate:+.1%}")
    return found


def _named_improvement(
    name: str,
    *,
    result: GateResult,
    pairs: Mapping[str, _Pair],
    relative: Mapping[str, tuple[float, float]],
    gated: Mapping[str, list[str]],
    before: Mapping[str, Any],
    after: Mapping[str, Any],
    required: frozenset[str],
    min_slice_items: int,
) -> str | None:
    metric, slice_name = parse_improve(name)
    if slice_name is None and (metric in MEASURE_UNITS or metric in COST_IMPROVE_NAMES):
        if metric in MEASURE_UNITS:
            if metric not in result.measures:
                raise GateError(f"--improve {name}: measure metric is in neither report")
            first, second = result.measures[metric]["before"], result.measures[metric]["after"]
        else:
            first, second = relative[metric]
        return (
            f"improved: {name} {change_rate(first, second):+.1%}"
            if improves_relative(first, second)
            else None
        )
    if metric not in required:
        raise GateError(f"--improve {name}: unknown metric")
    if slice_name is None:
        first, second = _stat(before, after, pairs, metric)
    else:
        if metric in SET_LEVEL_METRICS or slice_name not in gated:
            raise GateError(f"--improve {name}: slice {slice_name} cannot be compared for {metric}")
        applicable = _applicable(pairs[metric], gated[slice_name])
        if len(applicable) < min_slice_items:
            raise GateError(
                f"--improve {name}: slice {slice_name} has {len(applicable)} items, below {min_slice_items}"
            )
        first, second = pairs[metric].mean(applicable)
    return f"improved: {name} {second - first:+.4f}" if improves_quality(first, second) else None


def compare(
    before: dict[str, Any],
    after: dict[str, Any],
    *,
    samples: int,
    seed: int,
    zero_drop: Sequence[str] = (),
    improve: Sequence[str] = (),
    guard: bool = False,
    min_slice_items: int = DEFAULT_MIN_SLICE_ITEMS,
    max_dropped_share: float = DEFAULT_MAX_DROPPED_SHARE,
) -> GateResult:
    """The M6 gate (index R1, R19, R20): no required metric drops over 2 % relative, and one named win."""
    if guard and improve:
        raise GateError("--guard needs no improvement, so it cannot be combined with --improve")
    required = _check_envelope(before, after)
    _check_cost(before, after)
    result = GateResult(guard=guard)
    result.dropped_ids, result.dropped_share = _dropped(before, after, required, max_dropped_share)
    pairs = _quality(result, before, after, required, samples, seed, frozenset(result.dropped_ids))
    gated = _gated_slices(before, after)
    _zero_drop(result, before, after, pairs, gated, zero_drop)
    _slice_gate(result, pairs, gated, min_slice_items)
    _measures(result, before, after, frozenset(parse_improve(name)[0] for name in improve))
    relative = _relative(result, before, after)
    if improve:
        for name in improve:
            reason = _named_improvement(
                name,
                result=result,
                pairs=pairs,
                relative=relative,
                gated=gated,
                before=before,
                after=after,
                required=required,
                min_slice_items=min_slice_items,
            )
            if reason:
                result.reasons.append(reason)
    else:
        result.reasons.extend(
            f"improved: {name} {entry['delta']:+.4f}"
            for name, entry in result.metrics.items()
            if entry["status"] == STATUS_IMPROVED
        )
        result.reasons.extend(
            f"improved: {name} {change_rate(*relative[name]):+.1%}"
            for name in sorted(relative)
            if improves_relative(*relative[name])
        )
    return result
