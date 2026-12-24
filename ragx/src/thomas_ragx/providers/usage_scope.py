import asyncio
import math
from collections.abc import AsyncIterator, Sequence
from contextlib import AbstractAsyncContextManager, AbstractContextManager, asynccontextmanager
from contextvars import ContextVar, Token
from decimal import Decimal
from time import perf_counter
from types import TracebackType
from typing import Final, Protocol
from uuid import UUID

import structlog

from thomas_ragx.db.pool import Pool
from thomas_ragx.platform.constants import OUTCOME_ERROR, OUTCOME_SUCCESS
from thomas_ragx.platform.timing import elapsed_ms
from thomas_ragx.providers import usage_repository
from thomas_ragx.providers.usage import ProviderUsage, collect_usage
from thomas_ragx.providers.usage_repository import (
    COST_SOURCE_PRICE_TABLE,
    COST_SOURCE_PROVIDER,
    COST_SOURCE_UNKNOWN,
    UsageRow,
)

FLOW_KB_SEARCH: Final = "kb_search"
FLOW_ATTACHMENT_SEARCH: Final = "attachment_search"
FLOW_INGEST: Final = "ingest"
FLOW_ATTACHMENT_INDEX: Final = "attachment_index"
FLOW_PROBE: Final = "probe"
# Operator probes (/ui) have no org: the platform bucket keeps `org_id` NOT NULL without inventing a tenant.
PLATFORM_ORG_ID: Final = "platform"
log = structlog.get_logger(__name__)
_scope_open: ContextVar[bool] = ContextVar("usage_scope_open", default=False)
# A request cancelled mid-flush must not lose rows for calls the provider already billed.
_flushes_in_flight: set[asyncio.Task[None]] = set()


class UsageStore(Protocol):
    async def write(self, rows: Sequence[UsageRow]) -> None: ...


class UsageRecorder(Protocol):
    def observe_usage_record(
        self, operation: str, cost_source: str, provider_kind: str, cost_usd: float | None
    ) -> None: ...

    def observe_usage_flush(self, outcome: str) -> None: ...


class PostgresUsageStore:
    def __init__(self, pool: Pool) -> None:
        self._pool = pool

    async def write(self, rows: Sequence[UsageRow]) -> None:
        async with self._pool.connection() as conn:
            await usage_repository.insert_rows(conn, rows)


def _parsed_uuid(value: str | None) -> UUID | None:
    # Attribution is data for a report, never a key to trust: a malformed id becomes "unattributed".
    if value is None:
        return None
    try:
        return UUID(value)
    except ValueError:
        return None


def resolve_cost(usage: ProviderUsage) -> tuple[Decimal | None, str]:
    """Provider-reported cost first, then the registry price, else unknown (NULL, never 0)."""
    cost = usage.cost
    if cost is not None and math.isfinite(cost) and cost >= 0:
        return Decimal(str(cost)), COST_SOURCE_PROVIDER
    model = usage.model
    if model is None or usage.input_tokens is None or usage.output_tokens is None:
        return None, COST_SOURCE_UNKNOWN
    input_price = model.record.input_cost_per_token
    output_price = model.record.output_cost_per_token
    if input_price is None:
        return None, COST_SOURCE_UNKNOWN
    total = usage.input_tokens * input_price
    # An input-only call (embedding, rerank) reports zero output tokens, so a missing output price is moot.
    if usage.output_tokens:
        if output_price is None:
            return None, COST_SOURCE_UNKNOWN
        total += usage.output_tokens * output_price
    return total, COST_SOURCE_PRICE_TABLE


class UsageScope:
    """Collects one request's or job's provider calls and writes them when it ends, even on failure."""

    def __init__(
        self,
        ledger: "UsageLedger",
        *,
        org_id: str,
        flow: str,
        request_id: str,
        kb_id: str | None,
        file_id: str | None,
        conversation_id: str | None,
    ) -> None:
        self._ledger = ledger
        self._org_id = org_id
        self._flow = flow
        self._request_id = request_id
        self._kb_id = _parsed_uuid(kb_id)
        self._file_id = _parsed_uuid(file_id)
        self._conversation_id = _parsed_uuid(conversation_id)
        self._sink: AbstractContextManager[list[ProviderUsage]] | None = None
        self._calls: list[ProviderUsage] = []
        self._marker: Token[bool] | None = None

    async def __aenter__(self) -> "UsageScope":
        self._sink = collect_usage()
        self._calls = self._sink.__enter__()
        self._marker = _scope_open.set(True)
        return self

    async def __aexit__(
        self, exc_type: type[BaseException] | None, exc: BaseException | None, tb: TracebackType | None
    ) -> None:
        if self._marker is not None:
            _scope_open.reset(self._marker)
        if self._sink is not None:
            self._sink.__exit__(None, None, None)
        await self._ledger.flush(self._rows())

    def _rows(self) -> list[UsageRow]:
        rows = []
        for usage in self._calls:
            operation = usage.detail.operation
            if operation is None:
                continue
            cost, source = resolve_cost(usage)
            kind = usage.provider_kind or (usage.model.access.kind.value if usage.model else "")
            name = usage.model_name or (usage.model.record.name if usage.model else "")
            rows.append(
                UsageRow(
                    org_id=self._org_id,
                    flow=self._flow,
                    operation=operation,
                    provider_kind=kind,
                    model_name=name,
                    cost_usd=cost,
                    cost_source=source,
                    outcome=usage.detail.outcome,
                    kb_id=self._kb_id,
                    file_id=self._file_id,
                    conversation_id=self._conversation_id,
                    model_id=usage.model.record.id if usage.model else None,
                    units=usage.detail.units,
                    input_tokens=usage.input_tokens,
                    output_tokens=usage.output_tokens,
                    error_code=usage.detail.error_code,
                    duration_ms=usage.detail.duration_ms,
                    request_id=self._request_id,
                )
            )
        return rows


class UsageLedger:
    """Builds scopes and owns the one place a flush can fail; a failure never reaches the request or job."""

    def __init__(self, store: UsageStore, recorder: UsageRecorder, *, flush_timeout_seconds: float) -> None:
        self._store = store
        self._recorder = recorder
        self._timeout = flush_timeout_seconds

    def scope(
        self,
        *,
        org_id: str,
        flow: str,
        request_id: str,
        kb_id: str | None = None,
        file_id: str | None = None,
        conversation_id: str | None = None,
    ) -> UsageScope:
        return UsageScope(
            self,
            org_id=org_id,
            flow=flow,
            request_id=request_id,
            kb_id=kb_id,
            file_id=file_id,
            conversation_id=conversation_id,
        )

    def scope_if_none(
        self, *, org_id: str, flow: str, request_id: str, kb_id: str | None = None
    ) -> AbstractAsyncContextManager[None]:
        """A probe inside an already attributed request keeps that attribution; a bare probe gets its own."""
        return self._joined(org_id, flow, request_id, kb_id)

    @asynccontextmanager
    async def _joined(
        self, org_id: str, flow: str, request_id: str, kb_id: str | None
    ) -> AsyncIterator[None]:
        if _scope_open.get():
            yield
            return
        async with self.scope(org_id=org_id, flow=flow, request_id=request_id, kb_id=kb_id):
            yield

    async def _write(self, rows: Sequence[UsageRow]) -> None:
        async with asyncio.timeout(self._timeout):
            await self._store.write(rows)

    async def flush(self, rows: Sequence[UsageRow]) -> None:
        if not rows:
            return  # an empty scope costs no database call
        started = perf_counter()
        task = asyncio.ensure_future(self._write(rows))
        _flushes_in_flight.add(task)
        task.add_done_callback(_flushes_in_flight.discard)
        try:
            await asyncio.shield(task)
        except Exception as exc:  # usage must never fail the request or the job that spent the money
            self._recorder.observe_usage_flush(OUTCOME_ERROR)
            log.error(  # noqa: TRY400
                "provider usage flush failed",
                request_id=rows[0].request_id,
                count=len(rows),
                error_type=type(exc).__name__,
                duration_ms=elapsed_ms(started),
            )
            return
        self._recorder.observe_usage_flush(OUTCOME_SUCCESS)
        for row in rows:
            self._recorder.observe_usage_record(
                row.operation,
                row.cost_source,
                row.provider_kind,
                None if row.cost_usd is None else float(row.cost_usd),
            )
