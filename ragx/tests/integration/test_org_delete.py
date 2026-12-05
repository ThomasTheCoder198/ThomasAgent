import io
from uuid import uuid4

import pytest
from minio import Minio
from qdrant_client import AsyncQdrantClient
from qdrant_client.models import FieldCondition, Filter, MatchValue, PointStruct
from redis.asyncio import Redis

from tests.integration.api_client import api_client, bearer
from tests.integration.test_kb_api import _provision
from thomas_ragx.db.outbox import (
    PURGE_KIND_KB,
    PURGE_KIND_ORG,
    STREAM_INGEST_REQUESTED,
    STREAM_KB_PURGE_REQUESTED,
)
from thomas_ragx.db.pool import Pool
from thomas_ragx.kb.storage import PREVIEW_BUCKET, RAW_BUCKET, ObjectStorage
from thomas_ragx.providers.usage_repository import UsageRow, insert_rows
from thomas_ragx.retrieval.qdrant_store import QdrantStore, tenant_filter
from thomas_ragx.worker.consumer import StreamMessage
from thomas_ragx.worker.handlers import PurgeHandler

pytestmark = pytest.mark.integration


async def test_org_delete_purges_storage_and_preserves_other_org(
    pool: Pool, redis: Redis, minio: Minio, qdrant: AsyncQdrantClient
) -> None:
    async with api_client(pool) as (client, app):
        alpha = await _provision(client, app, "delete-alpha")
        beta = await _provision(client, app, "delete-beta")
        store = QdrantStore(qdrant, upsert_batch_size=2)
        async with pool.connection() as conn:
            rows = await (
                await conn.execute(b"SELECT id, org_id, collection_name, embedding_dims FROM knowledge_bases")
            ).fetchall()
        for row in rows:
            await store.ensure_collection(row["collection_name"], row["embedding_dims"])
            await qdrant.upsert(
                row["collection_name"],
                points=[
                    PointStruct(
                        id=str(uuid4()),
                        vector={"dense": [0.1] * row["embedding_dims"]},
                        payload={"org_id": row["org_id"], "kb_id": str(row["id"])},
                    )
                ],
                wait=True,
            )
            for bucket in (RAW_BUCKET, PREVIEW_BUCKET):
                minio.put_object(bucket, f"{row['org_id']}/{row['id']}/private", io.BytesIO(b"private"), 7)
            await redis.set(f"org:{row['org_id']}:cache", "private")
            await redis.xadd(STREAM_INGEST_REQUESTED, {"org_id": row["org_id"], "payload": "private"})
        orphan = rows[0]
        await qdrant.upsert(
            orphan["collection_name"],
            points=[
                PointStruct(
                    id=str(uuid4()),
                    vector={"dense": [0.1] * orphan["embedding_dims"]},
                    payload={"org_id": "delete-alpha", "kb_id": str(uuid4())},
                )
            ],
            wait=True,
        )
        async with pool.connection() as conn:
            await insert_rows(
                conn,
                [
                    UsageRow(
                        "delete-alpha",
                        "kb_search",
                        "embedding",
                        "openrouter",
                        "m",
                        None,
                        "unknown",
                        "success",
                    ),
                    UsageRow(
                        "delete-beta", "kb_search", "embedding", "openrouter", "m", None, "unknown", "success"
                    ),
                ],
            )
        denied = await client.delete("/v1/orgs/delete-alpha", headers=bearer("delete-beta", "org:provision"))
        assert denied.status_code == 403
        accepted = await client.delete(
            "/v1/orgs/delete-alpha", headers=bearer("delete-alpha", "org:provision")
        )
        assert accepted.status_code == 202, accepted.text
        again = await client.delete("/v1/orgs/delete-alpha", headers=bearer("delete-alpha", "org:provision"))
        assert again.status_code == 202
        refused = await client.put(
            "/v1/orgs/delete-alpha",
            json={"name": "resurrection", "externalParsing": False, "settingsVersion": 2},
            headers=bearer("delete-alpha", "org:provision"),
        )
        assert refused.status_code == 409
        purge = PurgeHandler(pool, ObjectStorage(minio), store, redis)
        message = StreamMessage(
            STREAM_KB_PURGE_REQUESTED,
            "1-0",
            str(uuid4()),
            "delete-alpha",
            "job_org-delete-test",
            {"kind": PURGE_KIND_ORG},
            1,
        )
        await purge(message)
        await purge(message)
        gone = await client.delete("/v1/orgs/delete-alpha", headers=bearer("delete-alpha", "org:provision"))
        assert gone.status_code == 404
        for path, scope in (
            ("/v1/knowledge-bases", "kb:read"),
            ("/v1/manifest", "kb:read"),
            ("/v1/jobs/ingest-summary", "jobs:admin"),
        ):
            read = await client.get(path, headers=bearer("delete-alpha", scope))
            assert read.status_code == 404, read.text
        for row in rows:
            remaining = await store.count(row["collection_name"], tenant_filter(row["org_id"], row["id"]))
            assert remaining == (0 if row["org_id"] == "delete-alpha" else 1)
        for collection in (await qdrant.get_collections()).collections:
            counted = await qdrant.count(
                collection.name,
                count_filter=Filter(
                    must=[FieldCondition(key="org_id", match=MatchValue(value="delete-alpha"))]
                ),
                exact=True,
            )
            assert counted.count == 0
        for bucket in (RAW_BUCKET, PREVIEW_BUCKET):
            objects = list(minio.list_objects(bucket, recursive=True))
            assert len(objects) == 1
            assert objects[0].object_name.startswith("delete-beta/")
        assert await redis.get("org:delete-alpha:cache") is None
        assert await redis.get("org:delete-beta:cache") == "private"
        entries = await redis.xrange(STREAM_INGEST_REQUESTED)
        assert [fields["org_id"] for _, fields in entries] == ["delete-beta"]
        async with pool.connection() as conn:
            for table in (
                "knowledge_bases",
                "kb_files",
                "outbox",
                "idempotency_keys",
                "doc_nodes",
                "doc_blocks",
                "kb_tables",
            ):
                from psycopg import sql

                result = await (
                    await conn.execute(
                        sql.SQL("SELECT count(*) AS n FROM {} WHERE org_id = %s").format(
                            sql.Identifier(table)
                        ),
                        ("delete-alpha",),
                    )
                ).fetchone()
                assert result["n"] == 0
            assert await (
                await conn.execute(b"SELECT id FROM orgs WHERE id = %s", ("delete-beta",))
            ).fetchone()
        assert alpha["defaultKbId"] != beta["defaultKbId"]
        async with pool.connection() as conn:
            kept = await (await conn.execute(b"SELECT org_id FROM provider_usage")).fetchall()
        assert [row["org_id"] for row in kept] == ["delete-beta"]  # the deleted org's usage goes with it
        kb_purge = StreamMessage(
            STREAM_KB_PURGE_REQUESTED,
            "2-0",
            str(uuid4()),
            "delete-beta",
            "job_kb-purge-test",
            {"kind": PURGE_KIND_KB, "kb_id": str(beta["defaultKbId"])},
            1,
        )
        await purge(kb_purge)
        async with pool.connection() as conn:
            kept = await (await conn.execute(b"SELECT org_id FROM provider_usage")).fetchall()
        assert [row["org_id"] for row in kept] == ["delete-beta"]  # a KB purge keeps its spend history
