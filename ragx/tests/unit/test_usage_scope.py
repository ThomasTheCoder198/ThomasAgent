import asyncio
from collections.abc import Sequence
from decimal import Decimal
from uuid import uuid4

import pytest
from pydantic import SecretStr

from thomas_ragx.providers.usage import (
    OPERATION_EMBEDDING,
    OPERATION_RERANK,
    CallDetail,
    record_usage,
    record_vendor_usage,
)
from thomas_ragx.providers.usage_repository import UsageRow
from thomas_ragx.providers.usage_scope import (
    FLOW_INGEST,
    FLOW_KB_SEARCH,
    PLATFORM_ORG_ID,
    UsageLedger,
    resolve_cost,
)
from thomas_ragx.registry.model import (
    Capability,
    ModelHandle,
    ModelRecord,
    ModelSource,
    ProviderAccess,
    ProviderKind,
)


def _handle(
    input_price: str | None = "1e-7",
    output_price: str | None = "4e-7",
    kind: ProviderKind = ProviderKind.OPENROUTER,
) -> ModelHandle:
    record = ModelRecord(
        uuid4(),
        uuid4(),
        "m",
        frozenset({Capability.EMBEDDING}),
        False,
        4,
        None,
        None if input_price is None else Decimal(input_price),
        None if output_price is None else Decimal(output_price),
        ModelSource.MANUAL,
    )
    return ModelHandle(record, ProviderAccess(kind, "", SecretStr("sk")))


class MemoryStore:
    def __init__(self, fail: bool = False) -> None:
        self.batches: list[Sequence[UsageRow]] = []
        self.fail = fail

    async def write(self, rows: Sequence[UsageRow]) -> None:
        if self.fail:
            raise RuntimeError("database is down")
        self.batches.append(rows)


class Metrics:
    def __init__(self) -> None:
        self.records: list[tuple[str, str, str, float | None]] = []
        self.flushes: list[str] = []

    def observe_usage_record(
        self, operation: str, cost_source: str, provider_kind: str, cost_usd: float | None
    ) -> None:
        self.records.append((operation, cost_source, provider_kind, cost_usd))

    def observe_usage_flush(self, outcome: str) -> None:
        self.flushes.append(outcome)


def _ledger(store: MemoryStore, metrics: Metrics) -> UsageLedger:
    return UsageLedger(store, metrics, flush_timeout_seconds=1.0)


def _detail(operation: str = OPERATION_EMBEDDING, units: int | None = 2) -> CallDetail:
    return CallDetail(operation=operation, units=units, duration_ms=7)


async def test_scope_flushes_attributed_rows_from_gathered_tasks() -> None:
    store, metrics, model = MemoryStore(), Metrics(), _handle()
    kb_id, conversation_id = uuid4(), uuid4()

    async def call(cost: float) -> None:
        record_usage(model, cost=cost, input_tokens=3, output_tokens=0, detail=_detail())

    async with _ledger(store, metrics).scope(
        org_id="org-a",
        flow=FLOW_KB_SEARCH,
        request_id="req-1",
        kb_id=str(kb_id),
        conversation_id=str(conversation_id),
    ):
        await asyncio.gather(call(0.1), call(0.2))
    [rows] = store.batches
    assert sorted(r.cost_usd or 0 for r in rows) == [Decimal("0.1"), Decimal("0.2")]
    assert {(r.org_id, r.flow, r.request_id, r.kb_id, r.conversation_id) for r in rows} == {
        ("org-a", FLOW_KB_SEARCH, "req-1", kb_id, conversation_id)
    }
    assert {(r.operation, r.provider_kind, r.model_name, r.model_id, r.units) for r in rows} == {
        (OPERATION_EMBEDDING, "openrouter", "m", model.record.id, 2)
    }
    assert metrics.flushes == ["success"]
    assert len(metrics.records) == 2


async def test_scope_flushes_in_finally_and_never_masks_the_body_exception() -> None:
    store = MemoryStore()

    class BoomError(Exception):
        pass

    with pytest.raises(BoomError):
        async with _ledger(store, Metrics()).scope(org_id="o", flow=FLOW_INGEST, request_id="r"):
            record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())
            raise BoomError
    assert len(store.batches[0]) == 1


async def test_a_failed_flush_is_swallowed_counted_and_the_body_exception_survives() -> None:
    metrics = Metrics()

    class BoomError(Exception):
        pass

    async with _ledger(MemoryStore(fail=True), metrics).scope(org_id="o", flow=FLOW_INGEST, request_id="r"):
        record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())
    assert metrics.flushes == ["error"]
    with pytest.raises(BoomError):
        async with _ledger(MemoryStore(fail=True), metrics).scope(
            org_id="o", flow=FLOW_INGEST, request_id="r"
        ):
            record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())
            raise BoomError
    assert metrics.flushes == ["error", "error"]


async def test_an_empty_scope_makes_no_store_call_and_counts_no_flush() -> None:
    store, metrics = MemoryStore(), Metrics()
    async with _ledger(store, metrics).scope(org_id="o", flow=FLOW_INGEST, request_id="r"):
        pass
    assert store.batches == [] and metrics.flushes == []


async def test_records_without_an_operation_are_priced_in_memory_but_never_persisted() -> None:
    store = MemoryStore()
    async with _ledger(store, Metrics()).scope(org_id="o", flow=FLOW_INGEST, request_id="r"):
        record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0)
    assert store.batches == []


async def test_a_scope_outside_any_ledger_scope_records_nothing() -> None:
    record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())  # no error


async def test_a_nested_join_scope_reuses_the_outer_attribution() -> None:
    store = MemoryStore()
    ledger = _ledger(store, Metrics())
    async with (
        ledger.scope(org_id="org-a", flow=FLOW_INGEST, request_id="r"),
        ledger.scope_if_none(org_id=PLATFORM_ORG_ID, flow=FLOW_KB_SEARCH, request_id="x"),
    ):
        record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())
    [rows] = store.batches
    assert [r.org_id for r in rows] == ["org-a"]


async def test_scope_if_none_opens_its_own_scope_when_none_is_open() -> None:
    store = MemoryStore()
    async with _ledger(store, Metrics()).scope_if_none(org_id=PLATFORM_ORG_ID, flow="probe", request_id="x"):
        record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())
    assert [r.org_id for r in store.batches[0]] == [PLATFORM_ORG_ID]


async def test_vendor_rows_carry_their_own_identity_and_unknown_cost_stays_null() -> None:
    store = MemoryStore()
    async with _ledger(store, Metrics()).scope(org_id="o", flow=FLOW_INGEST, request_id="r"):
        record_vendor_usage(
            provider_kind="datalab",
            model_name="balanced",
            cost=None,
            detail=CallDetail(operation="parse", units=3),
        )
    [row] = store.batches[0]
    assert (row.provider_kind, row.model_name, row.model_id, row.cost_usd, row.cost_source) == (
        "datalab",
        "balanced",
        None,
        None,
        "unknown",
    )


async def test_invalid_uuid_attribution_is_dropped_not_trusted() -> None:
    store = MemoryStore()
    async with _ledger(store, Metrics()).scope(
        org_id="o", flow=FLOW_KB_SEARCH, request_id="r", kb_id="not-a-uuid", file_id=None
    ):
        record_usage(_handle(), cost=0.1, input_tokens=1, output_tokens=0, detail=_detail())
    assert store.batches[0][0].kb_id is None


def test_provider_cost_wins_and_is_marked_provider() -> None:
    usage = _usage(cost=0.0000002, input_tokens=5, output_tokens=0)
    assert resolve_cost(usage) == (Decimal("2E-7"), "provider")


@pytest.mark.parametrize("bad", [-1.0, float("nan"), float("inf")])
def test_an_unusable_provider_cost_falls_through_to_the_price_table(bad: float) -> None:
    usage = _usage(cost=bad, input_tokens=10, output_tokens=0)
    assert resolve_cost(usage) == (Decimal("0.000001"), "price_table")


def test_input_only_call_is_priced_from_the_input_price_even_without_an_output_price() -> None:
    usage = _usage(cost=None, input_tokens=10, output_tokens=0, output_price=None)
    assert resolve_cost(usage) == (Decimal("0.000001"), "price_table")


def test_output_tokens_need_an_output_price() -> None:
    assert resolve_cost(_usage(cost=None, input_tokens=10, output_tokens=5, output_price=None)) == (
        None,
        "unknown",
    )
    assert resolve_cost(_usage(cost=None, input_tokens=10, output_tokens=5)) == (
        Decimal("0.000003"),
        "price_table",
    )


def test_missing_tokens_or_price_is_unknown_never_zero() -> None:
    assert resolve_cost(_usage(cost=None, input_tokens=None, output_tokens=None)) == (None, "unknown")
    assert resolve_cost(_usage(cost=None, input_tokens=10, output_tokens=None)) == (None, "unknown")
    assert resolve_cost(_usage(cost=None, input_tokens=10, output_tokens=0, input_price=None)) == (
        None,
        "unknown",
    )


def _usage(
    *,
    cost: float | None,
    input_tokens: int | None,
    output_tokens: int | None,
    input_price: str | None = "1e-7",
    output_price: str | None = "4e-7",
):  # type: ignore[no-untyped-def]
    from thomas_ragx.providers.usage import ProviderUsage

    return ProviderUsage(
        _handle(input_price, output_price), cost, input_tokens, output_tokens, _detail(OPERATION_RERANK)
    )


async def test_concurrent_scopes_in_separate_tasks_never_see_each_others_calls() -> None:
    store, metrics, model = MemoryStore(), Metrics(), _handle()
    ledger = _ledger(store, metrics)
    both_open = asyncio.Barrier(2)

    async def request(org_id: str, cost: float) -> None:
        async with ledger.scope(org_id=org_id, flow=FLOW_KB_SEARCH, request_id=f"req-{org_id}"):
            await both_open.wait()  # both scopes are open before either records
            record_usage(model, cost=cost, input_tokens=1, output_tokens=0, detail=_detail())
            await both_open.wait()

    await asyncio.gather(request("org-a", 0.1), request("org-b", 0.2))
    by_org = {rows[0].org_id: [(r.org_id, r.request_id, r.cost_usd) for r in rows] for rows in store.batches}
    assert by_org == {
        "org-a": [("org-a", "req-org-a", Decimal("0.1"))],
        "org-b": [("org-b", "req-org-b", Decimal("0.2"))],
    }
