import re
from collections.abc import Sequence
from typing import Final

import structlog
from redis.asyncio import Redis

from thomas_ragx.db.outbox import KNOWN_STREAMS
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.worker.consumer import DEAD_LETTER_SUFFIX
from thomas_ragx.worker.relay import FIELD_ORG_ID, FIELD_OUTBOX_ID, FIELD_PAYLOAD, FIELD_REQUEST_ID

REPLAYED_FIELDS: Final = (FIELD_PAYLOAD, FIELD_REQUEST_ID, FIELD_ORG_ID, FIELD_OUTBOX_ID)
ENTRY_ID_PATTERN: Final = re.compile(r"(?:0|[1-9][0-9]{0,19})-(?:0|[1-9][0-9]{0,19})")
ENTRY_ID_COMPONENT_MAX: Final = 18_446_744_073_709_551_615
REPLAY_SCRIPT: Final = """
local org_id = ARGV[1]
local all_orgs = ARGV[2] == '1'
local field_count = tonumber(ARGV[3])
local id_count_index = field_count + 5
local id_count = tonumber(ARGV[id_count_index])
local entries = {}
local function matches_org(fields)
    if all_orgs then return true end
    for index = 1, #fields, 2 do
        if fields[index] == ARGV[4] and fields[index + 1] == org_id then return true end
    end
    return false
end
if id_count == -1 then
    local all_entries = redis.call('XRANGE', KEYS[2], '-', '+')
    for _, entry in ipairs(all_entries) do
        if matches_org(entry[2]) then table.insert(entries, entry) end
    end
else
    for offset = 1, id_count do
        local entry_id = ARGV[id_count_index + offset]
        local found = redis.call('XRANGE', KEYS[2], entry_id, entry_id)
        if #found == 0 or not matches_org(found[1][2]) then return -1 end
        table.insert(entries, found[1])
    end
end
local moved = 0
for _, entry in ipairs(entries) do
    local output = {}
    for field_index = 1, field_count do
        local name = ARGV[4 + field_index]
        local value = ''
        for pair_index = 1, #entry[2], 2 do
            if entry[2][pair_index] == name then value = entry[2][pair_index + 1] end
        end
        table.insert(output, name)
        table.insert(output, value)
    end
    redis.call('XADD', KEYS[1], '*', unpack(output))
    redis.call('XDEL', KEYS[2], entry[1])
    moved = moved + 1
end
return moved
"""
DISCARD_SCRIPT: Final = """
local entries = redis.call('XRANGE', KEYS[1], ARGV[1], ARGV[1])
if #entries == 0 then return 0 end
local fields = entries[1][2]
for index = 1, #fields, 2 do
    if fields[index] == ARGV[2] and fields[index + 1] == ARGV[3] then
        return redis.call('XDEL', KEYS[1], ARGV[1])
    end
end
return 0
"""
log = structlog.get_logger(__name__)


def is_valid_entry_id(entry_id: str) -> bool:
    match = ENTRY_ID_PATTERN.fullmatch(entry_id)
    if match is None:
        return False
    return all(int(part) <= ENTRY_ID_COMPONENT_MAX for part in entry_id.split("-"))


class DeadLetterReplayer:
    """Moves dead letters back to their stream as fresh entries; the handler's claim makes a rerun safe."""

    def __init__(self, redis: Redis) -> None:
        self._redis = redis

    async def replay(self, stream: str, entry_ids: Sequence[str] | None, org_id: str | None = None) -> int:
        if stream not in KNOWN_STREAMS:
            raise AppError(ErrorCode.VALIDATION_FAILED)
        dead_letters = stream + DEAD_LETTER_SUFFIX
        if entry_ids is not None and any(not is_valid_entry_id(entry_id) for entry_id in entry_ids):
            raise AppError(ErrorCode.DEAD_LETTER_NOT_FOUND)
        wanted = None if entry_ids is None else list(dict.fromkeys(entry_ids))
        arguments: list[str | int] = [
            org_id or "",
            int(org_id is None),
            len(REPLAYED_FIELDS),
            FIELD_ORG_ID,
            *REPLAYED_FIELDS,
        ]
        if wanted is None:
            arguments.append(-1)
        else:
            arguments.extend((len(wanted), *wanted))
        replayed = int(await self._redis.eval(REPLAY_SCRIPT, 2, stream, dead_letters, *arguments))
        if replayed < 0:
            raise AppError(ErrorCode.DEAD_LETTER_NOT_FOUND)
        if wanted is not None:
            for entry_id in wanted:
                log.info("dead letter replayed", id=entry_id, stream=stream)
        elif replayed:
            log.info("dead letters replayed", stream=stream, count=replayed)
        return replayed
