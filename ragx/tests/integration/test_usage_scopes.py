import base64
import json
from decimal import Decimal
from types import SimpleNamespace
from typing import Any
from uuid import UUID, uuid4

import pytest
from opentelemetry.trace import NoOpTracer

from tests.integration.api_client import api_client, bearer
from tests.integration.test_kb_api import _provision
from tests.tokens import mint
from thomas_ragx.db.outbox import (
    STREAM_ATTACHMENT_REQUESTED,
    STREAM_INGEST_REQUESTED,
    STREAM_KB_PURGE_REQUESTED,
)
from thomas_ragx.db.pool import Pool
from thomas_ragx.providers.usage import OPERATION_EMBEDDING, OPERATION_RERANK, CallDetail, record_usage
from thomas_ragx.providers.usage_scope import PostgresUsageStore, UsageLedger
from thomas_ragx.registry.model import (
    Capability,
    ModelHandle,
    ModelRecord,
    ModelSource,
    ProviderAccess,
    ProviderKind,
)
from thomas_ragx.retrieval.search_service import SearchAnswer
from thomas_ragx.worker.consumer import StreamMessage
from thomas_ragx.worker.run import _traced

pytestmark = pytest.mark.integration
ORG = "org-usage"
CONVERSATION = str(uuid4())


def _handle() -> ModelHandle:
    record = ModelRecord(
        uuid4(),
        uuid4(),
        "emb",
        frozenset({Capability.EMBEDDING}),
        False,
        4,
        None,
        None,
        None,
        ModelSource.MANUAL,
    )
    return ModelHandle(record, ProviderAccess(ProviderKind.OPENROUTER, "", None))


class SpendingSearch:
    """Stands in for SearchService: spends like an embedding plus a rerank call, returns no evidence."""

    async def _spend(self) -> SearchAnswer:
        model = _handle()
        record_usage(
            model,
            cost=0.0000002,
            input_tokens=5,
            output_tokens=0,
            detail=CallDetail(operation=OPERATION_EMBEDDING, units=1),
        )
        record_usage(
            model,
            cost=None,
            input_tokens=None,
            output_tokens=None,
            detail=CallDetail(operation=OPERATION_RERANK),
        )
        return SearchAnswer([], True)

    async def search(self, *_: Any) -> SearchAnswer:
        return await self._spend()

    async def search_conversation(self, *_: Any) -> SearchAnswer:
        return await self._spend()


async def _rows(pool: Pool) -> list[dict[str, Any]]:
    async with pool.connection() as conn:
        return await (
            await conn.execute(b"SELECT * FROM provider_usage ORDER BY operation, created_at")
        ).fetchall()


async def test_kb_search_writes_attributed_rows_from_the_signed_claims(pool: Pool) -> None:
    async with api_client(pool) as (client, app):
        provisioned = await _provision(client, app, ORG)
        app.state.tool_service._search = SpendingSearch()
        kb_id = str(provisioned["defaultKbId"])
        response = await client.post(
            "/v1/tools/kb_search",
            json={"query": "anything"},
            headers=bearer(ORG, "tool:kb_search", kb_id),
        )
        request_id = response.headers["X-Request-Id"]
    rows = await _rows(pool)
    assert [r["operation"] for r in rows] == ["embedding", "rerank"]
    assert {(r["org_id"], r["flow"], r["kb_id"], r["request_id"]) for r in rows} == {
        (ORG, "kb_search", UUID(kb_id), request_id)
    }
    assert rows[0]["cost_usd"] == Decimal("0.0000002") and rows[0]["cost_source"] == "provider"
    assert rows[1]["cost_usd"] is None and rows[1]["cost_source"] == "unknown"


async def test_attachment_search_writes_rows_with_the_conversation_claim(pool: Pool) -> None:
    async with api_client(pool) as (client, app):
        await _provision(client, app, ORG)
        app.state.attachment_search._search = SpendingSearch()
        token = mint(ORG, "tool:attachment_search", None, cv=CONVERSATION)
        claims = json.loads(base64.urlsafe_b64decode(token.split(".")[1] + "=="))
        response = await client.post(
            "/v1/tools/attachment_search",
            json={"query": "anything"},
            headers={"Authorization": f"Bearer {token}", "X-Request-Id": claims["rid"]},
        )
        assert response.status_code == 200, response.text
    rows = await _rows(pool)
    assert {(r["org_id"], r["flow"], r["conversation_id"], r["request_id"]) for r in rows} == {
        (ORG, "attachment_search", UUID(CONVERSATION), claims["rid"])
    }


async def test_a_search_without_spend_writes_nothing(pool: Pool) -> None:
    async with api_client(pool) as (client, app):
        provisioned = await _provision(client, app, ORG)

        class Quiet:
            async def search(self, *_: Any) -> SearchAnswer:
                return SearchAnswer([], True)

        app.state.tool_service._search = Quiet()
        await client.post(
            "/v1/tools/kb_search",
            json={"query": "anything"},
            headers=bearer(ORG, "tool:kb_search", str(provisioned["defaultKbId"])),
        )
    assert await _rows(pool) == []


def _message(stream: str, **payload: str) -> StreamMessage:
    return StreamMessage(stream, "1-0", "outbox", ORG, "job-1", payload, 1)


def _ledger(pool: Pool) -> UsageLedger:
    metrics = SimpleNamespace(observe_usage_record=lambda *a: None, observe_usage_flush=lambda *a: None)
    return UsageLedger(PostgresUsageStore(pool), metrics, flush_timeout_seconds=5.0)  # type: ignore[arg-type]


async def test_worker_ingest_job_flushes_rows_even_when_the_handler_fails(pool: Pool) -> None:
    kb_id, file_id = uuid4(), uuid4()

    async def failing(message: StreamMessage) -> None:
        await SpendingSearch()._spend()
        raise RuntimeError("provider failed after the spend")

    run = _traced(NoOpTracer(), STREAM_INGEST_REQUESTED, failing, _ledger(pool))
    with pytest.raises(RuntimeError, match="provider failed"):
        await run(_message(STREAM_INGEST_REQUESTED, kb_id=str(kb_id), file_id=str(file_id)))
    rows = await _rows(pool)
    assert {(r["org_id"], r["flow"], r["kb_id"], r["file_id"], r["request_id"]) for r in rows} == {
        (ORG, "ingest", kb_id, file_id, "job-1")
    }


async def test_worker_attachment_job_uses_the_attachment_index_flow(pool: Pool) -> None:
    attachment_id = uuid4()

    async def spending(message: StreamMessage) -> None:
        await SpendingSearch()._spend()

    run = _traced(NoOpTracer(), STREAM_ATTACHMENT_REQUESTED, spending, _ledger(pool))
    await run(_message(STREAM_ATTACHMENT_REQUESTED, attachment_id=str(attachment_id)))
    assert {r["flow"] for r in await _rows(pool)} == {"attachment_index"}


async def test_worker_purge_jobs_open_no_scope(pool: Pool) -> None:
    async def spending(message: StreamMessage) -> None:
        await SpendingSearch()._spend()

    await _traced(NoOpTracer(), STREAM_KB_PURGE_REQUESTED, spending, _ledger(pool))(
        _message(STREAM_KB_PURGE_REQUESTED)
    )
    assert await _rows(pool) == []
