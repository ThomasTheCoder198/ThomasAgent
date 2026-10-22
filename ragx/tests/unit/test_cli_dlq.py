import asyncio
from types import SimpleNamespace
from typing import Any

import pytest
import typer
from structlog.testing import capture_logs

from thomas_ragx import cli
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError


class FakeRedis:
    def __init__(self) -> None:
        self.closed = False

    async def aclose(self) -> None:
        self.closed = True


def test_dlq_replay_logs_catalog_code_and_exits_without_traceback(monkeypatch: pytest.MonkeyPatch) -> None:
    redis = FakeRedis()

    class FailingReplayer:
        def __init__(self, _: Any) -> None:
            pass

        async def replay(self, *_: Any) -> int:
            raise AppError(ErrorCode.DEAD_LETTER_NOT_FOUND)

    monkeypatch.setattr(cli, "create_redis", lambda _: redis)
    monkeypatch.setattr(cli, "DeadLetterReplayer", FailingReplayer)
    with capture_logs() as logs, pytest.raises(typer.Exit) as raised:
        asyncio.run(cli._replay(SimpleNamespace(), "thomas.ingest.requested", ["bad-id"]))
    assert raised.value.exit_code == 1
    assert redis.closed
    [failure] = [event for event in logs if event.get("event") == "dlq replay failed"]
    assert failure["code"] == ErrorCode.DEAD_LETTER_NOT_FOUND.value
