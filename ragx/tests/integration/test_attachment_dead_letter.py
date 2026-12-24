import asyncio
import contextlib
from collections.abc import AsyncIterator, Awaitable, Callable
from typing import Any
from unittest.mock import AsyncMock
from uuid import UUID

import pytest
from fastapi import FastAPI
from minio import Minio
from opentelemetry.trace import NoOpTracer
from redis.asyncio import Redis

from tests.integration.api_client import api_client
from tests.integration.test_attachments_api import ORG, headers, presign
from tests.integration.test_kb_api import _provision
from thomas_ragx.db.outbox import STREAM_ATTACHMENT_REQUESTED
from thomas_ragx.db.pool import Pool
from thomas_ragx.worker.consumer import DEAD_LETTER_SUFFIX
from thomas_ragx.worker.dlq import DeadLetterReplayer
from thomas_ragx.worker.run import run_worker

pytestmark = pytest.mark.integration
DEAD_LETTERS = STREAM_ATTACHMENT_REQUESTED + DEAD_LETTER_SUFFIX
WAIT_SECONDS = 20
POLL_SECONDS = 0.05


@contextlib.asynccontextmanager
async def running_worker(app: FastAPI, tmp_path: Any) -> AsyncIterator[None]:
    """The real worker process wiring, with two deliveries and no backoff to speak of."""
    config = app.state.config.model_copy(
        update={
            "stream_max_deliveries": 2,
            "retry_base_delay_seconds": POLL_SECONDS,
            "retry_max_delay_seconds": POLL_SECONDS,
            "outbox_poll_interval_seconds": POLL_SECONDS,
            "stream_block_milliseconds": int(POLL_SECONDS * 1000),
            "work_dir": str(tmp_path),
            "worker_heartbeat_file": str(tmp_path / "heartbeat"),
        }
    )
    stop = asyncio.Event()
    worker = asyncio.create_task(run_worker(config, app.state.resources, NoOpTracer(), stop))
    try:
        yield
    finally:
        stop.set()
        await asyncio.wait_for(worker, WAIT_SECONDS)


async def eventually(check: Callable[[], Awaitable[bool]]) -> None:
    async with asyncio.timeout(WAIT_SECONDS):
        while not await check():
            await asyncio.sleep(POLL_SECONDS)


async def attachment_row(pool: Pool, attachment_id: str) -> tuple[str, str | None]:
    async with pool.connection() as conn:
        row = await (
            await conn.execute(
                b"SELECT status, error_code FROM chat_attachments WHERE id=%s", (UUID(attachment_id),)
            )
        ).fetchone()
    assert row is not None
    return row["status"], row["error_code"]


async def test_an_attachment_that_keeps_failing_is_marked_failed_and_a_replay_finishes_it(
    pool: Pool, minio: Minio, minio_config: dict[str, Any], redis: Redis, redis_url: str, tmp_path: Any
) -> None:
    async with api_client(pool, redis_url=redis_url, minio_config=minio_config) as (client, app):
        await _provision(client, app, ORG)
        attachment = await presign(client)
        confirmed = await client.post(f"/v1/attachments/{attachment}/confirm", headers=headers())
        assert confirmed.status_code == 200, confirmed.text
        storage = app.state.resources.storage
        download = storage.download_to
        # Not an AppError, so `extract` records nothing itself: only the dead letter can fail the row.
        storage.download_to = AsyncMock(side_effect=OSError("disk full"))

        async def dead_lettered() -> bool:
            return bool(await redis.xlen(DEAD_LETTERS))

        async with running_worker(app, tmp_path):
            await eventually(dead_lettered)

        assert await attachment_row(pool, attachment) == ("failed", "INTERNAL_ERROR")

        storage.download_to = download
        assert await DeadLetterReplayer(redis).replay(STREAM_ATTACHMENT_REQUESTED, None) == 1

        async def ready() -> bool:
            return await attachment_row(pool, attachment) == ("ready", None)

        async with running_worker(app, tmp_path):
            await eventually(ready)
