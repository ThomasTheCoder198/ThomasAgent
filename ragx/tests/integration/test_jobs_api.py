import asyncio
from datetime import datetime
from typing import Any
from uuid import uuid4

import pytest
from minio import Minio
from redis.asyncio import Redis

from tests.integration.api_client import api_client, bearer
from tests.integration.ingest_support import uploaded_file
from thomas_ragx.db.outbox import STREAM_INGEST_REQUESTED, STREAM_KB_PURGE_REQUESTED
from thomas_ragx.db.pool import Pool
from thomas_ragx.worker.consumer import DEAD_LETTER_SUFFIX, FIELD_DELIVERIES, FIELD_ERROR, FIELD_ORIGINAL_ID
from thomas_ragx.worker.dlq import DeadLetterReplayer
from thomas_ragx.worker.relay import FIELD_ORG_ID, FIELD_OUTBOX_ID, FIELD_PAYLOAD, FIELD_REQUEST_ID

pytestmark = pytest.mark.integration
STREAM = STREAM_INGEST_REQUESTED
OTHER_STREAM = STREAM_KB_PURGE_REQUESTED


async def _add_dead_letter(redis: Redis, stream: str, org_id: str, file_id: str, request_id: str) -> str:
    return await redis.xadd(
        stream + DEAD_LETTER_SUFFIX,
        {
            FIELD_PAYLOAD: f'{{"file_id":"{file_id}","kb_id":"kb-{org_id}","secret":"private"}}',
            FIELD_REQUEST_ID: request_id,
            FIELD_ORG_ID: org_id,
            FIELD_OUTBOX_ID: f"outbox-{file_id}",
            FIELD_ERROR: "INGEST_PARSE_FAILED",
            FIELD_DELIVERIES: "3",
            FIELD_ORIGINAL_ID: "1-0",
        },
    )


async def test_lists_only_this_orgs_dead_letters_newest_first(
    pool: Pool, redis: Redis, redis_url: str
) -> None:
    first = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a1", "req_00000000-0000-0000-0000-000000000001"
    )
    second = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a2", "req_00000000-0000-0000-0000-000000000002"
    )
    await _add_dead_letter(redis, STREAM, "org-b", "file-b", "req_00000000-0000-0000-0000-000000000003")
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.get("/v1/jobs/dead-letters", headers=bearer("org-a", "jobs:admin"))
    assert response.status_code == 200, response.text
    data = response.json()["data"]
    assert [item["entryId"] for item in data] == [second, first]
    assert all("payload" not in item and "secret" not in str(item) for item in data)
    assert all(item["failedAt"].endswith("Z") for item in data)


async def test_dead_letters_of_another_org_are_invisible(pool: Pool, redis: Redis, redis_url: str) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        listed = await client.get("/v1/jobs/dead-letters", headers=bearer("org-b", "jobs:admin"))
        replayed = await client.post(
            "/v1/jobs/dead-letters/replay",
            json={"stream": STREAM, "entryIds": [entry_id]},
            headers=bearer("org-b", "jobs:admin"),
        )
    assert listed.status_code == 200 and listed.json()["data"] == []
    assert replayed.status_code == 404 and replayed.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"
    assert len(await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)) == 1


async def test_discard_of_another_orgs_entry_is_not_found(pool: Pool, redis: Redis, redis_url: str) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.delete(
            f"/v1/jobs/dead-letters/{STREAM}/{entry_id}", headers=bearer("org-b", "jobs:admin")
        )
    assert response.status_code == 404 and response.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"
    assert len(await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)) == 1


async def test_discard_of_malformed_or_unknown_entry_id_is_not_found(
    pool: Pool, redis: Redis, redis_url: str
) -> None:
    async with api_client(pool, redis_url=redis_url) as (client, _):
        malformed = await client.delete(
            f"/v1/jobs/dead-letters/{STREAM}/garbage", headers=bearer("org-a", "jobs:admin")
        )
        unknown = await client.delete(
            f"/v1/jobs/dead-letters/{STREAM}/1234567890123-0", headers=bearer("org-a", "jobs:admin")
        )
    for response in (malformed, unknown):
        assert response.status_code == 404
        assert response.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"


async def test_discard_of_leading_zero_entry_id_alias_is_not_found(
    pool: Pool, redis: Redis, redis_url: str
) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    timestamp, sequence = entry_id.split("-", maxsplit=1)
    alias = f"0{timestamp}-{sequence}"
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.delete(
            f"/v1/jobs/dead-letters/{STREAM}/{alias}", headers=bearer("org-a", "jobs:admin")
        )
    assert response.status_code == 404
    assert response.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"
    assert await redis.xrange(STREAM) == []
    assert len(await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)) == 1


async def test_replay_with_empty_org_id_does_not_replay_all_orgs(redis: Redis) -> None:
    await _add_dead_letter(redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001")
    replayed = await DeadLetterReplayer(redis).replay(STREAM, None, org_id="")
    assert replayed == 0
    assert await redis.xrange(STREAM) == []
    assert len(await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)) == 1


async def test_replay_mixed_org_ids_is_all_or_nothing(pool: Pool, redis: Redis, redis_url: str) -> None:
    own_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    foreign_id = await _add_dead_letter(
        redis, STREAM, "org-b", "file-b", "req_00000000-0000-0000-0000-000000000002"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.post(
            "/v1/jobs/dead-letters/replay",
            json={"stream": STREAM, "entryIds": [own_id, foreign_id]},
            headers=bearer("org-a", "jobs:admin"),
        )
    assert response.status_code == 404 and response.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"
    assert await redis.xrange(STREAM) == []
    assert len(await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)) == 2


async def test_replay_moves_entry_back_with_its_fields(pool: Pool, redis: Redis, redis_url: str) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.post(
            "/v1/jobs/dead-letters/replay",
            json={"stream": STREAM, "entryIds": [entry_id]},
            headers=bearer("org-a", "jobs:admin"),
        )
    assert response.status_code == 200 and response.json()["data"] == {"replayed": 1}
    [(_, fields)] = await redis.xrange(STREAM)
    assert set(fields) == {FIELD_PAYLOAD, FIELD_REQUEST_ID, FIELD_ORG_ID, FIELD_OUTBOX_ID}
    assert (
        fields[FIELD_ORG_ID] == "org-a"
        and fields[FIELD_REQUEST_ID] == "req_00000000-0000-0000-0000-000000000001"
    )
    assert await redis.xrange(STREAM + DEAD_LETTER_SUFFIX) == []


async def test_replay_twice_adds_one_entry(pool: Pool, redis: Redis, redis_url: str) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        body = {"stream": STREAM, "entryIds": [entry_id]}
        first = await client.post(
            "/v1/jobs/dead-letters/replay", json=body, headers=bearer("org-a", "jobs:admin")
        )
        second = await client.post(
            "/v1/jobs/dead-letters/replay", json=body, headers=bearer("org-a", "jobs:admin")
        )
    assert first.json()["data"]["replayed"] == 1
    assert second.status_code == 404 and second.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"
    assert len(await redis.xrange(STREAM)) == 1


async def test_concurrent_replay_of_one_entry_has_one_winner(
    pool: Pool, redis: Redis, redis_url: str
) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        responses = await asyncio.gather(
            *(
                client.post(
                    "/v1/jobs/dead-letters/replay",
                    json={"stream": STREAM, "entryIds": [entry_id]},
                    headers=bearer("org-a", "jobs:admin"),
                )
                for _ in range(8)
            )
        )
    assert sorted(response.status_code for response in responses) == [200] + [404] * 7
    winner = next(response for response in responses if response.status_code == 200)
    assert winner.json()["data"]["replayed"] == 1
    assert len(await redis.xrange(STREAM)) == 1
    assert await redis.xrange(STREAM + DEAD_LETTER_SUFFIX) == []


async def test_replay_all_replays_only_this_org(pool: Pool, redis: Redis, redis_url: str) -> None:
    await _add_dead_letter(redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001")
    await _add_dead_letter(redis, STREAM, "org-b", "file-b", "req_00000000-0000-0000-0000-000000000002")
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.post(
            "/v1/jobs/dead-letters/replay",
            json={"stream": STREAM, "entryIds": None},
            headers=bearer("org-a", "jobs:admin"),
        )
    assert response.json()["data"]["replayed"] == 1
    assert len(await redis.xrange(STREAM)) == 1
    remaining = await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)
    assert len(remaining) == 1 and remaining[0][1][FIELD_ORG_ID] == "org-b"


async def test_replay_leading_zero_alias_never_duplicates_entry(
    pool: Pool, redis: Redis, redis_url: str
) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    timestamp, sequence = entry_id.split("-", maxsplit=1)
    alias = f"0{timestamp}-{sequence}"
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.post(
            "/v1/jobs/dead-letters/replay",
            json={"stream": STREAM, "entryIds": [entry_id, alias]},
            headers=bearer("org-a", "jobs:admin"),
        )
    if response.status_code == 404:
        assert response.json()["error"]["code"] == "DEAD_LETTER_NOT_FOUND"
        assert await redis.xrange(STREAM) == []
        assert len(await redis.xrange(STREAM + DEAD_LETTER_SUFFIX)) == 1
    else:
        assert response.status_code == 200 and response.json()["data"]["replayed"] == 1
        assert len(await redis.xrange(STREAM)) == 1
        assert await redis.xrange(STREAM + DEAD_LETTER_SUFFIX) == []


async def test_discard_deletes_without_replaying(pool: Pool, redis: Redis, redis_url: str) -> None:
    entry_id = await _add_dead_letter(
        redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001"
    )
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.delete(
            f"/v1/jobs/dead-letters/{STREAM}/{entry_id}", headers=bearer("org-a", "jobs:admin")
        )
    assert response.status_code == 204
    assert await redis.xrange(STREAM) == [] and await redis.xrange(STREAM + DEAD_LETTER_SUFFIX) == []


async def test_list_pages_newest_first_across_streams_with_a_cursor(
    pool: Pool, redis: Redis, redis_url: str
) -> None:
    async with api_client(pool, redis_url=redis_url, jobs_dead_letter_page_limit=2) as (client, _):
        ids = []
        for index in range(3):
            ids.append(
                await _add_dead_letter(
                    redis,
                    STREAM,
                    "org-a",
                    f"file-a-{index}",
                    f"req_00000000-0000-0000-0000-{index + 1:012d}",
                )
            )
        ids.append(
            await _add_dead_letter(
                redis, OTHER_STREAM, "org-a", "file-purge", "req_00000000-0000-0000-0000-000000000004"
            )
        )
        headers = bearer("org-a", "jobs:admin")
        too_big = await client.get("/v1/jobs/dead-letters?limit=3", headers=headers)
        first = await client.get("/v1/jobs/dead-letters?limit=2", headers=headers)
        cursor = first.json()["meta"]["page"]["cursor"]
        second = await client.get(f"/v1/jobs/dead-letters?limit=2&cursor={cursor}", headers=headers)
    assert too_big.status_code == 400
    assert first.status_code == 200 and second.status_code == 200, second.text
    seen = [item["entryId"] for item in first.json()["data"] + second.json()["data"]]
    assert len(seen) == 4 and set(seen) == set(ids)
    assert second.json()["meta"]["page"]["cursor"] is None
    assert seen == sorted(seen, key=lambda entry: tuple(map(int, entry.split("-"))), reverse=True)


async def test_payload_is_reduced_to_ids(pool: Pool, redis: Redis, redis_url: str) -> None:
    await _add_dead_letter(redis, STREAM, "org-a", "file-a", "req_00000000-0000-0000-0000-000000000001")
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.get("/v1/jobs/dead-letters", headers=bearer("org-a", "jobs:admin"))
    item = response.json()["data"][0]
    assert "payload" not in item
    assert item["ids"] == {"fileId": "file-a", "kbId": "kb-org-a"}
    assert "secret" not in response.text


async def test_wrong_scope_is_forbidden(pool: Pool, redis_url: str) -> None:
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.get("/v1/jobs/dead-letters", headers=bearer("org-a", "kb:read"))
    assert response.status_code == 403


async def test_ingest_summary_counts_by_status(
    pool: Pool, minio_config: dict[str, Any], minio: Minio, redis_url: str
) -> None:
    _kb_id, pending_id = await uploaded_file(pool, minio_config, "pending.md", b"pending")
    ready_id = (await uploaded_file(pool, minio_config, "ready.md", b"ready"))[1]
    failed_id = (await uploaded_file(pool, minio_config, "failed.md", b"failed"))[1]
    other_pending_id = (await uploaded_file(pool, minio_config, "pending-other.md", b"other"))[1]
    deleted_id = (await uploaded_file(pool, minio_config, "deleted.md", b"deleted"))[1]
    uploading_id = uuid4()
    async with pool.connection() as conn:
        await conn.execute(b"UPDATE kb_files SET status = 'ready' WHERE id = %s", (ready_id,))
        await conn.execute(b"UPDATE kb_files SET status = 'failed' WHERE id = %s", (failed_id,))
        await conn.execute(b"UPDATE kb_files SET org_id = 'org-other' WHERE id = %s", (other_pending_id,))
        await conn.execute(
            b"INSERT INTO kb_files (id, org_id, kb_id, name, content_type, size_bytes, status) "
            b"VALUES (%s, 'org-ingest', %s, 'unfinished.md', 'text/markdown', 10, 'uploading')",
            (uploading_id, _kb_id),
        )
        await conn.execute(b"UPDATE kb_files SET deleted_at = now() WHERE id = %s", (deleted_id,))
        pending = await (
            await conn.execute(b"SELECT created_at FROM kb_files WHERE id = %s", (pending_id,))
        ).fetchone()
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.get("/v1/jobs/ingest-summary", headers=bearer("org-ingest", "jobs:admin"))
    assert response.status_code == 200, response.text
    data = response.json()["data"]
    assert data["byStatus"] == {"pending": 1, "ready": 1, "failed": 1}
    assert "uploading" not in data["byStatus"]
    assert datetime.fromisoformat(data["oldestPendingAt"]) == pending["created_at"]
    assert data["oldestPendingAt"].endswith("Z")


async def test_ingest_summary_of_an_org_without_files_is_empty(pool: Pool, redis_url: str) -> None:
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.get("/v1/jobs/ingest-summary", headers=bearer("org-empty", "jobs:admin"))
    assert response.status_code == 200
    assert response.json()["data"] == {"byStatus": {}, "oldestPendingAt": None}


async def test_unknown_stream_is_rejected(pool: Pool, redis_url: str) -> None:
    async with api_client(pool, redis_url=redis_url) as (client, _):
        response = await client.get(
            "/v1/jobs/dead-letters?stream=unknown", headers=bearer("org-a", "jobs:admin")
        )
    assert response.status_code == 400 and response.json()["error"]["code"] == "VALIDATION_FAILED"
