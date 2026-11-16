from unittest.mock import AsyncMock

import pytest

from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.worker.consumer import StreamConsumer

STREAM = "thomas.ingest.requested"
FIELDS = {"org_id": "org-alpha", "payload": "{}", "request_id": "job_org-delete-worker-test"}


def consumer(redis: AsyncMock, deleted: AsyncMock, max_deliveries: int = 3) -> StreamConsumer:
    redis.xpending_range.return_value = []
    redis.xadd.return_value = "2-0"
    return StreamConsumer(redis, STREAM, "worker", max_deliveries, 0, 1, 1, is_org_deleted=deleted)


async def test_deleted_org_never_starts_a_queued_ingest() -> None:
    redis, deleted, handler = AsyncMock(), AsyncMock(return_value=True), AsyncMock()
    await consumer(redis, deleted)._handle("1-0", FIELDS, handler)
    handler.assert_not_awaited()
    redis.xdel.assert_awaited_once_with(STREAM, "1-0")
    redis.xadd.assert_not_awaited()


@pytest.mark.parametrize("max_deliveries,target", [(3, STREAM), (1, STREAM + ".dlq")])
async def test_deletion_racing_failure_cannot_recreate_a_retry_or_dead_letter(
    max_deliveries: int,
    target: str,
) -> None:
    redis = AsyncMock()
    deleted = AsyncMock(side_effect=[False, False, True])
    handler = AsyncMock(side_effect=AppError(ErrorCode.DEPENDENCY_TIMEOUT))
    await consumer(redis, deleted, max_deliveries)._handle("1-0", FIELDS, handler)
    redis.xdel.assert_awaited_once_with(target, "2-0")
    handler.assert_awaited_once()
