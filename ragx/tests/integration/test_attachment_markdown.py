from dataclasses import replace
from datetime import timedelta
from uuid import UUID

import pytest

from tests.integration.api_client import api_client
from tests.integration.search_support import registry_for
from tests.integration.test_attachments_api import ORG, headers, presign
from tests.integration.test_kb_api import _provision
from tests.rag_fakes import HashEmbedder
from thomas_ragx.attachments.indexing import AttachmentIndexer
from thomas_ragx.ingest.embedding_cache import CachedEmbedder
from thomas_ragx.kb.storage import ATTACHMENT_BUCKET, MARKDOWN_SUFFIX
from thomas_ragx.retrieval.qdrant_store import QdrantStore
from thomas_ragx.worker.sweeper import Sweeper

pytestmark = pytest.mark.integration

BODY = b"Hello previewable indexed attachment"


def object_names(minio) -> set[str]:
    return {str(o.object_name) for o in minio.list_objects(ATTACHMENT_BUCKET, recursive=True)}


async def indexed_attachment(client, app, pool, qdrant):
    """Returns (id, embedder, parse-call counter) after extracting a body larger than the inline limit."""
    service = app.state.attachment_service
    embedder = HashEmbedder(1536)
    stages = replace(
        service._indexer._indexing,
        embedder=CachedEmbedder(pool, embedder, batch_size=10),
        store=QdrantStore(qdrant, upsert_batch_size=64),
    )
    service._indexer = AttachmentIndexer(stages, registry_for(pool))
    parses: list[object] = []
    original = service._parser.parse

    async def counting_parse(*args, **kwargs):
        parses.append(args)
        return await original(*args, **kwargs)

    service._parser.parse = counting_parse
    aid = await presign(client, data=BODY)
    await client.post(f"/v1/attachments/{aid}/confirm", headers=headers())
    result = await service.extract(UUID(aid), org_id=ORG)
    assert result is not None
    assert result.mode == "indexed"
    return aid, embedder, parses


async def test_indexed_attachment_stores_markdown_without_extra_paid_calls(
    pool, minio, minio_config, qdrant, qdrant_url
):
    async with api_client(
        pool,
        minio_config=minio_config,
        qdrant_url=qdrant_url,
        attachment_inline_max_tokens=1,
        vi_tokenizer="none",
    ) as (client, app):
        await _provision(client, app, ORG)
        aid, embedder, parses = await indexed_attachment(client, app, pool, qdrant)
        key = next(n for n in object_names(minio) if n.endswith(aid))
        assert key + MARKDOWN_SUFFIX in object_names(minio)
        stat = minio.stat_object(ATTACHMENT_BUCKET, key + MARKDOWN_SUFFIX)
        assert stat.content_type.startswith("text/markdown")
        content = await client.get(f"/v1/attachments/{aid}/content", headers=headers("attachment:read"))
        assert content.status_code == 200, content.text
        data = content.json()["data"]
        assert data["mode"] == "indexed"
        assert data["markdown"] == BODY.decode()
        # One parse (the Datalab/vision-capable step) and the embedder only saw the indexer's chunks.
        assert len(parses) == 1
        assert sum(len(c) for c in embedder.calls) == 1


async def test_indexed_markdown_object_removed_on_delete_and_sweep(
    pool, minio, minio_config, qdrant, qdrant_url
):
    async with api_client(
        pool,
        minio_config=minio_config,
        qdrant_url=qdrant_url,
        attachment_inline_max_tokens=1,
        vi_tokenizer="none",
    ) as (client, app):
        await _provision(client, app, ORG)
        first, _, _ = await indexed_attachment(client, app, pool, qdrant)
        assert any(n.endswith(MARKDOWN_SUFFIX) for n in object_names(minio))
        deleted = await client.delete(f"/v1/attachments/{first}", headers=headers())
        assert deleted.status_code == 204, deleted.text
        assert not object_names(minio)
        await indexed_attachment(client, app, pool, qdrant)
        assert any(n.endswith(MARKDOWN_SUFFIX) for n in object_names(minio))
        async with pool.connection() as conn:
            await conn.execute("UPDATE chat_attachments SET expires_at=now()-interval '1 second'")
        sweep = Sweeper(pool, app.state.resources.storage, cutoff_age=timedelta(hours=1), interval_seconds=1)
        await sweep.sweep_once()
        assert not object_names(minio)


async def test_content_without_markdown_object_returns_null(pool, minio, minio_config):
    async with api_client(pool, minio_config=minio_config) as (client, app):
        await _provision(client, app, ORG)
        aid = await presign(client)
        await client.post(f"/v1/attachments/{aid}/confirm", headers=headers())
        await app.state.attachment_service.extract(UUID(aid), org_id=ORG)
        for name in object_names(minio):
            if name.endswith(MARKDOWN_SUFFIX):
                minio.remove_object(ATTACHMENT_BUCKET, name)
        content = await client.get(f"/v1/attachments/{aid}/content", headers=headers("attachment:read"))
        assert content.status_code == 200, content.text
        assert content.json()["data"]["markdown"] is None
        assert content.json()["data"]["mode"] == "inline"
