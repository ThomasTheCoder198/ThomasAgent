from uuid import uuid4

import pytest
from qdrant_client.models import PointStruct, SparseVector

from tests.integration.api_client import api_client
from tests.integration.search_support import registry_for, search_service_for
from tests.integration.test_attachments_api import CV, ORG, headers
from tests.integration.test_kb_api import _provision
from tests.rag_fakes import HashEmbedder
from thomas_ragx.kb.model import collection_name_for
from thomas_ragx.registry.model import Role
from thomas_ragx.retrieval.qdrant_store import QdrantStore, conversation_filter, tenant_filter

pytestmark = pytest.mark.integration


async def test_attachment_search_is_scoped_to_the_token_conversation(pool, qdrant, tmp_path):
    from thomas_ragx.attachments.search import AttachmentSearch

    async with api_client(pool) as (client, app):
        await _provision(client, app, ORG)
        registry = registry_for(pool)
        model = await registry.role_handle(Role.EMBEDDING)
        collection = collection_name_for(model.record.id, 1536)
        store = QdrantStore(qdrant, upsert_batch_size=64)
        await store.ensure_collection(collection, 1536)
        embedding = (await HashEmbedder(1536).embed(model, ["hello"]))[0]
        attachment = uuid4()
        kb = uuid4()
        points = []
        for cv, aid, kbid in [
            (CV, attachment, None),
            (str(uuid4()), uuid4(), None),
            (None, uuid4(), str(kb)),
        ]:
            payload = {
                "org_id": ORG,
                "attachment_id": str(aid),
                "file_id": str(aid),
                "version": 1,
                "node_id": str(uuid4()),
                "chunk_id": str(uuid4()),
                "file_name": "note.txt",
                "text": "hello",
                "blocks": [
                    {
                        "block_id": "b",
                        "char_start": 0,
                        "char_end": 5,
                        "locator": {"kind": "text_lines", "lineStart": 1, "lineEnd": 1},
                    }
                ],
            }
            if cv:
                payload["conversation_id"] = cv
            if kbid:
                payload["kb_id"] = kbid
            points.append(
                PointStruct(
                    id=str(uuid4()),
                    vector={"dense": embedding, "bm25": SparseVector(indices=[1], values=[1.0])},
                    payload=payload,
                )
            )
        await qdrant.upsert(collection, points, wait=True)
        async with pool.connection() as conn:
            await conn.execute(
                "INSERT INTO chat_attachments(id,org_id,conversation_id,name,extension,"
                "size_bytes,status,mode,expires_at) "
                "VALUES (%s,%s,%s,'note.txt','.txt',5,'ready','indexed',now()+interval '1 day')",
                (attachment, ORG, CV),
            )
        service = AttachmentSearch(search_service_for(pool, qdrant, tmp_path, registry, rerank_enabled=False))
        answer = await service.search(ORG, CV, "hello")
        assert [r.file_id for r in answer.results] == [attachment]
        assert await store.count(collection, tenant_filter(ORG, kb)) == 1
        assert await store.count(collection, conversation_filter(ORG, CV)) == 1
        await store.delete_attachment_points(collection, ORG, CV, attachment)
        assert await store.count(collection, conversation_filter(ORG, CV)) == 0


async def test_attachment_search_input_is_closed(pool):
    async with api_client(pool) as (client, app):
        await _provision(client, app, ORG)
        response = await client.post(
            "/v1/tools/attachment_search",
            json={"query": "hello", "conversationId": CV},
            headers=headers("tool:attachment_search"),
        )
        assert response.status_code == 400, response.text
        assert response.json()["error"]["code"] == "VALIDATION_FAILED"
        assert response.json()["error"]["details"]["fields"] == [
            {"field": "conversationId", "code": "EXTRA_FORBIDDEN"}
        ]


async def test_indexed_attachment_extract_search_and_delete(
    pool, minio, minio_config, qdrant, qdrant_url, tmp_path
):
    from dataclasses import replace
    from uuid import UUID

    from tests.integration.test_attachments_api import presign
    from thomas_ragx.attachments.indexing import AttachmentIndexer
    from thomas_ragx.attachments.search import AttachmentSearch
    from thomas_ragx.ingest.embedding_cache import CachedEmbedder

    async with api_client(
        pool,
        minio_config=minio_config,
        qdrant_url=qdrant_url,
        attachment_inline_max_tokens=1,
        vi_tokenizer="none",
    ) as (client, app):
        await _provision(client, app, ORG)
        service = app.state.attachment_service
        stages = replace(
            service._indexer._indexing,
            embedder=CachedEmbedder(pool, HashEmbedder(1536), batch_size=10),
            store=QdrantStore(qdrant, upsert_batch_size=64),
        )
        registry = registry_for(pool)
        service._indexer = AttachmentIndexer(stages, registry)
        app.state.attachment_search = AttachmentSearch(
            search_service_for(pool, qdrant, tmp_path, registry, rerank_enabled=False)
        )
        aid = await presign(client, data=b"Hello searchable attachment evidence")
        await client.post(f"/v1/attachments/{aid}/confirm", headers=headers())
        result = await service.extract(UUID(aid), org_id=ORG)
        assert result.mode == "indexed"
        model = await registry.role_handle(Role.EMBEDDING)
        collection = collection_name_for(model.record.id, 1536)
        points = await qdrant.scroll(collection, scroll_filter=conversation_filter(ORG, CV))
        assert points[0]
        assert "conversation_id" in (await qdrant.get_collection(collection)).payload_schema
        assert all("kb_id" not in p.payload for p in points[0])
        response = await client.post(
            "/v1/tools/attachment_search", json={"query": "Hello"}, headers=headers("tool:attachment_search")
        )
        assert response.status_code == 200, response.text
        assert response.json()["data"]["results"][0]["fileId"] == aid
        deleted = await client.delete(f"/v1/attachments/{aid}", headers=headers())
        assert deleted.status_code == 204, deleted.text
        assert await stages.store.count(collection, conversation_filter(ORG, CV)) == 0
