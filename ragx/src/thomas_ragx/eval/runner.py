from collections.abc import Callable, Sequence
from dataclasses import replace
from time import perf_counter
from typing import Any, Final
from uuid import UUID

from thomas_ragx.db.pool import Pool
from thomas_ragx.eval.cost import CallCost, ModelPrice, price_call, retrieval_cost
from thomas_ragx.eval.golden import Expected, GoldenItem, normalize
from thomas_ragx.eval.report import (
    P50,
    P95,
    SECONDS_PER_MINUTE,
    EvalReport,
    IngestThroughput,
    ItemOutcome,
    percentile,
)
from thomas_ragx.eval.slices import by_slice, slice_ids
from thomas_ragx.kb.model import KnowledgeBase
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND
from thomas_ragx.providers.usage import ProviderUsage, collect_usage
from thomas_ragx.retrieval.search_service import (
    SEARCHABLE_STATUSES,
    SearchAnswer,
    SearchFilters,
    SearchService,
)

NO_EVIDENCE_CATEGORIES: Final = frozenset({"A1", "A4", "A5"})
DEFAULT_KS: Final = (5, 8)
METRIC_RECALL: Final = "recall@{k}"
METRIC_MRR: Final = "mrr"
METRIC_LOCATOR: Final = "locatorAccuracy"
METRIC_NO_EVIDENCE: Final = "noEvidenceRate"


def _price_of(usage: ProviderUsage) -> ModelPrice | None:
    if usage.model is None:  # a vendor without a registry price (Datalab parsing)
        return None
    record = usage.model.record
    if record.input_cost_per_token is None or record.output_cost_per_token is None:
        return None
    return ModelPrice(float(record.input_cost_per_token), float(record.output_cost_per_token))


def _call_cost(usage: ProviderUsage) -> CallCost:
    return price_call(
        provider_usd=usage.cost,
        input_tokens=usage.input_tokens,
        output_tokens=usage.output_tokens,
        price=_price_of(usage),
    )


class EvalRunner:
    """Metrics of ruling C11; quotes resolve to blocks at run time, so parser changes cannot hide."""

    def __init__(
        self,
        pool: Pool,
        search: SearchService,
        *,
        ks: Sequence[int] = DEFAULT_KS,
        clock: Callable[[], float] = perf_counter,
    ) -> None:
        self._pool = pool
        self._search = search
        self._ks = tuple(ks)
        self._clock = clock

    async def _blocks_by_file(self, org_id: str, kb_id: UUID) -> dict[str, list[dict[str, Any]]]:
        async with self._pool.connection() as conn:
            rows = await (
                await conn.execute(
                    b"SELECT f.name, b.file_id, b.block_id, b.text, b.locator FROM doc_blocks b "
                    b"JOIN kb_files f ON f.id = b.file_id "
                    b"WHERE b.org_id = %s AND b.kb_id = %s AND f.deleted_at IS NULL AND f.status = ANY(%s)",
                    (org_id, kb_id, SEARCHABLE_STATUSES),
                )
            ).fetchall()
        found: dict[str, list[dict[str, Any]]] = {}
        for row in rows:
            found.setdefault(row["name"], []).append(dict(row))
        return found

    async def _throughput(self, org_id: str, kb_id: UUID) -> IngestThroughput:
        async with self._pool.connection() as conn:
            row = await (
                await conn.execute(
                    b"SELECT count(*) AS files, coalesce(sum(page_count), 0) AS pages, "
                    b"coalesce(sum(extract(epoch FROM ingested_at - created_at)), 0) AS seconds "
                    b"FROM kb_files "
                    b"WHERE org_id = %s AND kb_id = %s AND ingested_at IS NOT NULL AND deleted_at IS NULL",
                    (org_id, kb_id),
                )
            ).fetchone()
        assert row is not None  # noqa: S101 - an aggregate always returns one row
        minutes = float(row["seconds"]) / SECONDS_PER_MINUTE or 1.0
        return IngestThroughput(
            int(row["files"]), int(row["pages"]), int(row["files"]) / minutes, int(row["pages"]) / minutes
        )

    @staticmethod
    def _page_hit(answer_blocks: Sequence[Any], page: int | None) -> bool:
        return any(block.locator.get("page") == page for block in answer_blocks)

    @staticmethod
    def _hit(answer: SearchAnswer, expected: Sequence[Expected]) -> int | None:
        for result in answer.results:
            text = normalize(" ".join(block.text for block in result.blocks))
            for e in expected:
                if e.file != result.file_name:
                    continue
                # A figure entry has no quote: its evidence is the page.
                found = normalize(e.quote) in text if e.quote else EvalRunner._page_hit(result.blocks, e.page)
                if found:
                    return result.source
        return None

    @staticmethod
    def _locator_matches(
        answer: SearchAnswer, expected: Sequence[Expected], blocks: dict[str, list[dict[str, Any]]]
    ) -> tuple[bool, ...]:
        """The pre-M6 measure, kept under `legacy`: a quote no returned block holds is skipped."""
        matches = []
        for e in expected:
            if not e.quote:
                continue
            truth = [
                (b["block_id"], b["locator"])
                for b in blocks.get(e.file, [])
                if normalize(e.quote) in normalize(b["text"])
            ]
            cited = [
                (block.block_id, block.locator)
                for r in answer.results
                if r.file_name == e.file
                for block in r.blocks
                if normalize(e.quote) in normalize(block.text)
            ]
            if cited:
                matches.append(any(c in truth for c in cited))
        return tuple(matches)

    @staticmethod
    def _locator_score(
        answer: SearchAnswer, expected: Sequence[Expected], blocks: dict[str, list[dict[str, Any]]]
    ) -> float | None:
        """Defined for every item with `expected`, so two runs of one set hold the same ids (index R1)."""
        if not expected:
            return None
        hits = 0
        for e in expected:
            if e.quote:
                truth = [
                    (b["block_id"], b["locator"])
                    for b in blocks.get(e.file, [])
                    if normalize(e.quote) in normalize(b["text"])
                ]
                cited = [
                    (block.block_id, block.locator)
                    for r in answer.results
                    if r.file_name == e.file
                    for block in r.blocks
                    if normalize(e.quote) in normalize(block.text)
                ]
                hits += any(
                    c in truth for c in cited
                )  # an unretrieved quote scores 0 instead of being skipped
            else:
                hits += any(
                    EvalRunner._page_hit(r.blocks, e.page) for r in answer.results if r.file_name == e.file
                )
        return hits / len(expected)

    @staticmethod
    def _resolved(e: Expected, blocks: dict[str, list[dict[str, Any]]]) -> bool:
        live = blocks.get(e.file, [])
        if e.quote:
            return any(normalize(e.quote) in normalize(b["text"]) for b in live)
        return any(b["locator"].get("page") == e.page for b in live)

    def _scores(
        self, item: GoldenItem, answer: SearchAnswer, hit_rank: int | None, locator: float | None
    ) -> dict[str, float]:
        scores: dict[str, float] = {}
        if item.expected:
            for k in self._ks:
                scores[METRIC_RECALL.format(k=k)] = float(hit_rank is not None and hit_rank <= k)
            scores[METRIC_MRR] = 1 / hit_rank if hit_rank else 0.0
            if locator is not None:
                scores[METRIC_LOCATOR] = locator
        if item.category in NO_EVIDENCE_CATEGORIES:
            scores[METRIC_NO_EVIDENCE] = float(answer.insufficient_evidence)
        return scores

    async def run(self, org_id: str, kb: KnowledgeBase, items: Sequence[GoldenItem]) -> EvalReport:
        blocks = await self._blocks_by_file(org_id, kb.id)
        # A follow-up needs its history, which retrieval lacks; the end-to-end runner scores those items.
        ran = [item for item in items if not item.history]
        unresolved = [item.id for item in ran for e in item.expected if not self._resolved(e, blocks)]
        outcomes = []
        with collect_usage() as usage:
            for item in ran:
                started = self._clock()
                answer = await self._search.search(org_id, kb, item.question, SearchFilters())
                latency = (self._clock() - started) * MILLISECONDS_PER_SECOND
                hit_rank = self._hit(answer, item.expected) if item.expected else None
                outcomes.append(
                    ItemOutcome(
                        item.id,
                        item.category,
                        item.lang,
                        hit_rank,
                        self._locator_matches(answer, item.expected, blocks),
                        latency,
                        answer.insufficient_evidence,
                        self._scores(
                            item, answer, hit_rank, self._locator_score(answer, item.expected, blocks)
                        ),
                    )
                )
        report = self._report(ran, outcomes, unresolved, await self._throughput(org_id, kb.id))
        return replace(
            report,
            items=len(items),
            skipped_follow_up=len(items) - len(ran),
            cost=retrieval_cost([_call_cost(u) for u in usage], scored=len(ran)) if ran else {},
            slices=by_slice(outcomes, ran),
            slice_ids=slice_ids(items),
        )

    def _report(
        self,
        items: Sequence[GoldenItem],
        outcomes: list[ItemOutcome],
        unresolved: list[str],
        ingest: IngestThroughput,
    ) -> EvalReport:
        scored = [o for o, i in zip(outcomes, items, strict=True) if i.expected]
        recall = {
            k: sum(1 for o in scored if o.hit_rank is not None and o.hit_rank <= k) / max(len(scored), 1)
            for k in self._ks
        }
        mrr = sum(1 / o.hit_rank for o in scored if o.hit_rank) / max(len(scored), 1)
        matches = [m for o in scored for m in o.locator_matches]
        no_evidence = [o for o in outcomes if o.category in NO_EVIDENCE_CATEGORIES]
        latencies = [o.latency_ms for o in outcomes] or [0.0]
        return EvalReport(
            items=len(items),
            scored=len(scored),
            recall=recall,
            mrr=mrr,
            locator_accuracy=sum(matches) / len(matches) if matches else None,
            no_evidence_rate=(
                sum(o.insufficient_evidence for o in no_evidence) / len(no_evidence) if no_evidence else None
            ),
            unresolved=sorted(set(unresolved)),
            latency_ms_p50=percentile(latencies, P50),
            latency_ms_p95=percentile(latencies, P95),
            ingest=ingest,
            outcomes=outcomes,
        )
