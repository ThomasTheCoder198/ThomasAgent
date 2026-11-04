import json
from collections.abc import Sequence
from datetime import UTC, datetime
from typing import Any, Final, cast

import structlog
from redis.asyncio import Redis

from thomas_ragx.db.outbox import KNOWN_STREAMS
from thomas_ragx.platform.pagination import (
    CODE_INVALID,
    FIELD_CURSOR,
    decode_cursor,
    encode_cursor,
    field_error,
)
from thomas_ragx.platform.timing import MILLISECONDS_PER_SECOND, UTC_OFFSET_SUFFIX, UTC_SUFFIX
from thomas_ragx.worker.consumer import DEAD_LETTER_SUFFIX, FIELD_DELIVERIES, FIELD_ERROR
from thomas_ragx.worker.dlq import DISCARD_SCRIPT, DeadLetterReplayer, is_valid_entry_id
from thomas_ragx.worker.relay import FIELD_ORG_ID, FIELD_PAYLOAD, FIELD_REQUEST_ID

FIELD_FILE_ID: Final = "file_id"
FIELD_FILE_ID_CAMEL: Final = "fileId"
FIELD_KB_ID: Final = "kb_id"
FIELD_KB_ID_CAMEL: Final = "kbId"
FIELD_RUN_ID: Final = "run_id"
FIELD_RUN_ID_CAMEL: Final = "runId"
FIELD_CONVERSATION_ID: Final = "conversation_id"
FIELD_CONVERSATION_ID_CAMEL: Final = "conversationId"
FIELD_STREAM: Final = "stream"
FIELD_ENTRY_ID: Final = "entryId"
FIELD_FAILED_AT: Final = "failedAt"
FIELD_ERROR_CODE: Final = "errorCode"
FIELD_REQUEST_ID_CAMEL: Final = "requestId"
FIELD_IDS: Final = "ids"
DEFAULT_DELIVERIES: Final = 0
DEAD_LETTER_CURSOR_PARTS: Final = 2
log = structlog.get_logger(__name__)


def failed_at(entry_id: str) -> str:
    milliseconds = int(entry_id.split("-", maxsplit=1)[0])
    return (
        datetime.fromtimestamp(milliseconds / MILLISECONDS_PER_SECOND, UTC)
        .isoformat()
        .replace(UTC_OFFSET_SUFFIX, UTC_SUFFIX)
    )


def _payload_ids(raw: str) -> dict[str, str]:
    try:
        payload = json.loads(raw)
    except (json.JSONDecodeError, TypeError):
        return {}
    if not isinstance(payload, dict):
        return {}
    ids: dict[str, str] = {}
    for output, aliases in (
        (FIELD_FILE_ID_CAMEL, (FIELD_FILE_ID, FIELD_FILE_ID_CAMEL)),
        (FIELD_KB_ID_CAMEL, (FIELD_KB_ID, FIELD_KB_ID_CAMEL)),
        (FIELD_RUN_ID_CAMEL, (FIELD_RUN_ID, FIELD_RUN_ID_CAMEL)),
        (FIELD_CONVERSATION_ID_CAMEL, (FIELD_CONVERSATION_ID, FIELD_CONVERSATION_ID_CAMEL)),
    ):
        value = next((payload[key] for key in aliases if key in payload), None)
        if isinstance(value, str):
            ids[output] = value
    return ids


class DeadLetterAdmin:
    def __init__(self, redis: Redis) -> None:
        self._redis = redis
        self._replayer = DeadLetterReplayer(redis)

    async def list(
        self, org_id: str, streams: tuple[str, ...], limit: int, after: tuple[str, str] | None = None
    ) -> tuple[list[dict[str, Any]], bool]:
        """Newest first across streams; `after` is the (entry id, stream) of the last row already returned."""
        entries: list[dict[str, Any]] = []
        for stream in streams:
            raw_entries = cast(
                list[tuple[str, dict[str, str]]],
                await self._redis.xrevrange(stream + DEAD_LETTER_SUFFIX),
            )
            for entry_id, fields in raw_entries:
                if fields.get(FIELD_ORG_ID) != org_id:
                    continue
                item: dict[str, Any] = {
                    FIELD_STREAM: stream,
                    FIELD_ENTRY_ID: entry_id,
                    FIELD_FAILED_AT: failed_at(entry_id),
                    FIELD_ERROR_CODE: fields.get(FIELD_ERROR, ""),
                    FIELD_DELIVERIES: int(fields.get(FIELD_DELIVERIES) or DEFAULT_DELIVERIES),
                    FIELD_REQUEST_ID_CAMEL: fields.get(FIELD_REQUEST_ID, ""),
                    FIELD_IDS: _payload_ids(fields.get(FIELD_PAYLOAD, "")),
                }
                entries.append(item)
        entries.sort(key=_item_sort_key, reverse=True)
        if after is not None:
            boundary = _position_key(*after)
            entries = [item for item in entries if _item_sort_key(item) < boundary]
        return entries[:limit], len(entries) > limit

    async def replay(self, stream: str, entry_ids: Sequence[str] | None, org_id: str) -> int:
        return await self._replayer.replay(stream, entry_ids, org_id)

    async def discard(self, stream: str, entry_id: str, org_id: str) -> bool:
        if stream not in KNOWN_STREAMS or not is_valid_entry_id(entry_id):
            return False
        return bool(
            await self._redis.eval(
                DISCARD_SCRIPT,
                1,
                stream + DEAD_LETTER_SUFFIX,
                entry_id,
                FIELD_ORG_ID,
                org_id,
            )
        )


def _position_key(entry_id: str, stream: str) -> tuple[int, int, str]:
    timestamp, sequence = entry_id.split("-", maxsplit=1)
    return int(timestamp), int(sequence), stream


def _item_sort_key(item: dict[str, Any]) -> tuple[int, int, str]:
    return _position_key(cast(str, item[FIELD_ENTRY_ID]), cast(str, item[FIELD_STREAM]))


def dead_letter_cursor(item: dict[str, Any]) -> str:
    return encode_cursor([cast(str, item[FIELD_ENTRY_ID]), cast(str, item[FIELD_STREAM])])


def decode_dead_letter_cursor(value: str) -> tuple[str, str]:
    entry_id, stream = decode_cursor(value, DEAD_LETTER_CURSOR_PARTS)
    if stream not in KNOWN_STREAMS or not is_valid_entry_id(entry_id):
        raise field_error(FIELD_CURSOR, CODE_INVALID)
    return entry_id, stream
