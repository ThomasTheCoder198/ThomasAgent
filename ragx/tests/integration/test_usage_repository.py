from datetime import UTC, datetime, timedelta
from decimal import Decimal
from uuid import uuid4

import pytest

from thomas_ragx.db.pool import Pool
from thomas_ragx.providers import usage_repository as ledger
from thomas_ragx.providers.usage_repository import UsageRow

pytestmark = pytest.mark.integration

NOW = datetime(2026, 12, 5, 12, 0, tzinfo=UTC)


def _row(
    org_id: str = "org-a",
    *,
    operation: str = "embedding",
    model_name: str = "m1",
    kind: str = "openrouter",
    cost: Decimal | None = Decimal("0.0000002"),
    source: str = "provider",
) -> UsageRow:
    return UsageRow(
        org_id=org_id,
        flow="kb_search",
        operation=operation,
        provider_kind=kind,
        model_name=model_name,
        cost_usd=cost,
        cost_source=source,
        outcome="success",
        kb_id=uuid4(),
        request_id="req-1",
        input_tokens=5,
    )


async def test_insert_keeps_unknown_cost_null_and_fine_scale(pool: Pool) -> None:
    async with pool.connection() as conn:
        await ledger.insert_rows(conn, [_row(), _row(cost=None, source="unknown")])
        rows = await (
            await conn.execute(
                b"SELECT cost_usd, cost_source, request_id FROM provider_usage ORDER BY cost_usd"
            )
        ).fetchall()
    assert [r["cost_usd"] for r in rows] == [Decimal("0.0000002000"), None]
    assert {r["cost_source"] for r in rows} == {"provider", "unknown"}


async def test_insert_of_no_rows_is_a_noop(pool: Pool) -> None:
    async with pool.connection() as conn:
        await ledger.insert_rows(conn, [])
        assert (await (await conn.execute(b"SELECT count(*) AS n FROM provider_usage")).fetchone())["n"] == 0


async def test_report_groups_and_counts_unknown_rows_separately(pool: Pool) -> None:
    async with pool.connection() as conn:
        await ledger.insert_rows(
            conn,
            [
                _row(),
                _row(),
                _row(cost=None, source="unknown"),
                _row(operation="rerank", model_name="r1"),
                _row("org-b"),
            ],
        )
        groups = await ledger.report(conn, since=NOW - timedelta(days=1000), until=None, org_id="org-a")
        everyone = await ledger.report(conn, since=NOW - timedelta(days=1000), until=None, org_id=None)
    embedding = next(g for g in groups if g.operation == "embedding" and g.cost_source == "provider")
    assert (embedding.rows, embedding.unknown_rows, embedding.known_cost_usd) == (2, 0, Decimal("0.0000004"))
    unknown = next(g for g in groups if g.cost_source == "unknown")
    assert (unknown.rows, unknown.unknown_rows, unknown.known_cost_usd) == (1, 1, Decimal(0))
    assert sum(g.rows for g in groups) == 4  # org-b is excluded by the org filter
    assert sum(g.rows for g in everyone) == 5


async def test_report_window_excludes_rows_outside_since_and_until(pool: Pool) -> None:
    async with pool.connection() as conn:
        await ledger.insert_rows(conn, [_row()])
        await conn.execute(b"UPDATE provider_usage SET created_at = %s", (NOW,))
        inside = await ledger.report(
            conn, since=NOW - timedelta(hours=1), until=NOW + timedelta(hours=1), org_id=None
        )
        before = await ledger.report(conn, since=NOW + timedelta(hours=1), until=None, org_id=None)
        after = await ledger.report(
            conn, since=NOW - timedelta(days=2), until=NOW - timedelta(hours=1), org_id=None
        )
    assert sum(g.rows for g in inside) == 1
    assert before == [] and after == []


async def test_delete_org_and_retention_remove_only_their_rows(pool: Pool) -> None:
    async with pool.connection() as conn:
        await ledger.insert_rows(conn, [_row("org-a"), _row("org-b"), _row("org-b")])
        await conn.execute(
            b"UPDATE provider_usage SET created_at = %s WHERE org_id = 'org-b'", (NOW - timedelta(days=100),)
        )
        assert await ledger.delete_older_than(conn, NOW - timedelta(days=90)) == 2
        assert await ledger.delete_org(conn, "org-a") == 1
        assert (await (await conn.execute(b"SELECT count(*) AS n FROM provider_usage")).fetchone())["n"] == 0


async def test_the_cli_report_reads_the_ledger_and_scopes_by_org(pool: Pool, migrated_url: str) -> None:
    from pydantic import SecretStr

    from thomas_ragx import cli
    from thomas_ragx.platform.config import Config

    async with pool.connection() as conn:
        await ledger.insert_rows(conn, [_row(), _row(cost=None, source="unknown"), _row("org-b")])
    config = Config(minio_access_key="a", minio_secret_key="s", database_url=SecretStr(migrated_url))
    since = datetime.now(UTC) - timedelta(hours=1)
    mine = await cli._usage_report(config, since, None, "org-a")
    everyone = await cli._usage_report(config, since, None, None)
    assert (sum(g.rows for g in mine), sum(g.unknown_rows for g in mine)) == (2, 1)
    assert sum(g.rows for g in everyone) == 3
