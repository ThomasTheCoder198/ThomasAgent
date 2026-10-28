import math
from collections.abc import Sequence
from dataclasses import dataclass, field
from datetime import UTC, datetime
from typing import Any, Final

from thomas_ragx.eval.compare import KIND_RETRIEVAL, REPORT_SCHEMA, RETRIEVAL_METRICS

P50: Final = 0.5
P95: Final = 0.95
SECONDS_PER_MINUTE: Final = 60.0
COST_SOURCE_PROVIDER_CALLS: Final = "provider-calls"


def percentile(values: Sequence[float], fraction: float) -> float:
    ordered = sorted(values)
    return ordered[max(math.ceil(fraction * len(ordered)) - 1, 0)]


@dataclass(frozen=True)
class IngestThroughput:
    files: int
    pages: int
    files_per_minute: float
    pages_per_minute: float


@dataclass(frozen=True)
class ItemOutcome:
    id: str
    category: str
    lang: str
    hit_rank: int | None
    locator_matches: tuple[bool, ...]
    latency_ms: float
    insufficient_evidence: bool
    # Metric name -> this item's score, only for the metrics that apply to it (set-derived).
    scores: dict[str, float] = field(default_factory=dict)


@dataclass(frozen=True)
class EvalReport:
    items: int
    scored: int
    recall: dict[int, float]
    mrr: float
    locator_accuracy: float | None
    no_evidence_rate: float | None
    unresolved: list[str]
    latency_ms_p50: float
    latency_ms_p95: float
    ingest: IngestThroughput
    outcomes: list[ItemOutcome] = field(default_factory=list)
    skipped_follow_up: int = 0
    cost: dict[str, Any] = field(default_factory=dict)
    slices: dict[str, dict[str, dict[str, float | int]]] = field(default_factory=dict)
    slice_ids: dict[str, list[str]] = field(default_factory=dict)
    measures: dict[str, Any] | None = None

    def _metric(self, name: str) -> dict[str, Any]:
        per_item: list[dict[str, Any]] = [
            {"id": o.id, "score": o.scores[name]} for o in self.outcomes if name in o.scores
        ]
        value = sum(p["score"] for p in per_item) / len(per_item) if per_item else None
        return {
            "value": value,
            "n": len(per_item),
            "runs": [] if value is None else [value],
            "perItem": per_item,
        }

    def to_json(self, *, label: str = "", set_sha256: str = "") -> dict[str, Any]:
        """The `m6-report/1` envelope; the pre-M6 keys stay under `legacy` for one release."""
        envelope: dict[str, Any] = {
            "schema": REPORT_SCHEMA,
            "kind": KIND_RETRIEVAL,
            "label": label,
            "generatedAt": datetime.now(UTC).isoformat(),
            "setSha256": set_sha256,
            "costSource": COST_SOURCE_PROVIDER_CALLS,
            "counts": {
                "items": self.items,
                "scored": len(self.outcomes),
                "skippedFollowUp": self.skipped_follow_up,
            },
            "metrics": {name: self._metric(name) for name in sorted(RETRIEVAL_METRICS)},
            "slices": self.slices,
            "sliceIds": self.slice_ids,
            "cost": self.cost,
            "latencyMs": {"p50": self.latency_ms_p50, "p95": self.latency_ms_p95},
            "legacy": self._legacy(),
        }
        if self.measures is not None:
            envelope["measures"] = self.measures
        return envelope

    def _legacy(self) -> dict[str, Any]:
        return {
            "items": self.items,
            "scored": self.scored,
            "recall": {str(k): v for k, v in self.recall.items()},
            "mrr": self.mrr,
            "locatorAccuracy": self.locator_accuracy,
            "noEvidenceRate": self.no_evidence_rate,
            "unresolved": self.unresolved,
            "latencyMs": {"p50": self.latency_ms_p50, "p95": self.latency_ms_p95},
            "ingest": {
                "files": self.ingest.files,
                "pages": self.ingest.pages,
                "filesPerMinute": self.ingest.files_per_minute,
                "pagesPerMinute": self.ingest.pages_per_minute,
            },
            "outcomes": [
                {
                    "id": o.id,
                    "category": o.category,
                    "lang": o.lang,
                    "hitRank": o.hit_rank,
                    "locatorMatches": list(o.locator_matches),
                    "latencyMs": o.latency_ms,
                    "insufficientEvidence": o.insufficient_evidence,
                }
                for o in self.outcomes
            ],
        }
