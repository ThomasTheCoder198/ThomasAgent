from datetime import UTC, datetime, timedelta

import pytest

from thomas_ragx.db.pool import Pool
from thomas_ragx.kb.storage import ObjectStorage
from thomas_ragx.providers.usage_repository import UsageRow, insert_rows
from thomas_ragx.worker.sweeper import Sweeper

pytestmark = pytest.mark.integration
NOW = datetime(2026, 12, 5, 12, 0, tzinfo=UTC)


def _row(org: str) -> UsageRow:
    return UsageRow(org, "ingest", "embedding", "openrouter", "m", None, "unknown", "success")


async def test_the_sweeper_deletes_usage_older_than_the_retention_and_keeps_the_rest(
    pool: Pool, minio
) -> None:  # type: ignore[no-untyped-def]
    async with pool.connection() as conn:
        await insert_rows(conn, [_row("org-a"), _row("org-a"), _row("org-b")])
        await conn.execute(
            b"UPDATE provider_usage SET created_at = %s WHERE org_id = 'org-a'", (NOW - timedelta(days=91),)
        )
    sweeper = Sweeper(
        pool,
        ObjectStorage(minio),
        cutoff_age=timedelta(minutes=20),
        interval_seconds=1,
        now=lambda: NOW,
        usage_retention=timedelta(days=90),
    )
    result = await sweeper.sweep_once()
    assert result.usage_rows == 2
    async with pool.connection() as conn:
        kept = await (await conn.execute(b"SELECT org_id FROM provider_usage")).fetchall()
    assert [row["org_id"] for row in kept] == ["org-b"]


async def test_without_a_retention_the_sweeper_keeps_every_usage_row(pool: Pool, minio) -> None:  # type: ignore[no-untyped-def]
    async with pool.connection() as conn:
        await insert_rows(conn, [_row("org-a")])
        await conn.execute(b"UPDATE provider_usage SET created_at = %s", (NOW - timedelta(days=1000),))
    sweeper = Sweeper(
        pool, ObjectStorage(minio), cutoff_age=timedelta(minutes=20), interval_seconds=1, now=lambda: NOW
    )
    assert (await sweeper.sweep_once()).usage_rows == 0
    async with pool.connection() as conn:
        assert (await (await conn.execute(b"SELECT count(*) AS n FROM provider_usage")).fetchone())["n"] == 1
