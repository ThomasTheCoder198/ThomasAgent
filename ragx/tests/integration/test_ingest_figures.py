import asyncio
import json
from dataclasses import replace
from types import SimpleNamespace
from unittest.mock import AsyncMock
from uuid import UUID

import psycopg
import pymupdf
import pytest

from tests.integration.api_client import api_client, bearer, upload
from tests.integration.ingest_support import REQUEST_ID, pipeline_for
from tests.integration.search_support import registry_for, search_service_for
from tests.unit.test_chat import _handle
from thomas_ragx.db.migrate import load_migrations, migrate_down, migrate_up
from thomas_ragx.ingest.figure_describer import FigureConfig, FigureStage
from thomas_ragx.ingest.job import IngestJob
from thomas_ragx.kb.storage import PREVIEW_BUCKET
from thomas_ragx.parsing.model import Block, BlockType, ParsedDocument, ParseProvider, pdf_bbox
from thomas_ragx.registry.dev_seed import seed_dev_registry
from thomas_ragx.retrieval.qdrant_store import tenant_filter
from thomas_ragx.retrieval.search_service import SearchFilters

pytestmark = pytest.mark.integration


def synthetic_pdf():
    with pymupdf.open() as doc:
        for _ in range(2):
            page = doc.new_page(width=600, height=800)
            page.draw_rect((50, 50, 350, 350), color=(1, 0, 0))
        return doc.tobytes()


def parsed_figures():
    return ParsedDocument(
        tuple(
            Block(f"b-{i:04d}", BlockType.FIGURE, "Chart caption", pdf_bbox(page, (50, 50, 350, 350)))
            for i, page in enumerate((1, 2), start=1)
        ),
        ParseProvider.DATALAB,
        page_count=2,
    )


async def test_figures_flow_to_blocks_preview_index_and_search_with_org_isolation(
    pool, minio_config, minio, qdrant, tmp_path, monkeypatch
):
    content = synthetic_pdf()
    parsed = parsed_figures()
    vision = SimpleNamespace(describe=AsyncMock(return_value="Doanh thu tăng 42 phần trăm"))
    resolve = AsyncMock(return_value=_handle())
    async with api_client(pool, minio_config=minio_config) as (client, app):
        await seed_dev_registry(app.state.registry_service)
        for org, enabled in [("figure-a", True), ("figure-b", False)]:
            provisioned = await client.put(
                f"/v1/orgs/{org}",
                headers=bearer(org, "org:provision"),
                json={"name": org, "externalParsing": True, "settingsVersion": 1},
            )
            default_id = provisioned.json()["data"]["defaultKbId"]
            default = await client.get(f"/v1/knowledge-bases/{default_id}", headers=bearer(org, "kb:read"))
            assert default.json()["data"]["describeImages"] is False
            created = await client.post(
                "/v1/knowledge-bases",
                headers=bearer(org, "kb:write"),
                json={"name": "Figures", "describeImages": enabled},
            )
            assert created.status_code == 201, created.text
            assert created.json()["data"]["describeImages"] is enabled
            kb_id = created.json()["data"]["id"]
            rejected = await client.patch(
                f"/v1/knowledge-bases/{kb_id}",
                headers=bearer(org, "kb:write"),
                json={"name": "Figures", "describeImages": not enabled},
            )
            assert rejected.status_code == 400
            assert rejected.json()["error"]["code"] == "VALIDATION_FAILED"
            renamed = await client.patch(
                f"/v1/knowledge-bases/{kb_id}",
                headers=bearer(org, "kb:write"),
                json={"name": "Renamed figures"},
            )
            assert renamed.json()["data"]["describeImages"] is enabled
            stored = await upload(client, org, kb_id, "figures.pdf", content, REQUEST_ID)
            assert stored.status_code == 200, stored.text
            file_id = stored.json()["data"]["id"]
            pipeline = pipeline_for(pool, minio, qdrant, tmp_path)
            monkeypatch.setattr(pipeline._parser, "parse", AsyncMock(return_value=parsed))
            pipeline._indexing = replace(
                pipeline._indexing,
                figures=FigureStage(vision, resolve, FigureConfig(True, False, 150, 0.02, 2.0)),
            )
            await pipeline.run(IngestJob(org, UUID(kb_id), UUID(file_id), 1, REQUEST_ID))
            assert vision.describe.await_count == 1
            async with pool.connection() as conn:
                rows = await (
                    await conn.execute(
                        b"SELECT text, locator FROM doc_blocks WHERE file_id = %s ORDER BY position",
                        (file_id,),
                    )
                ).fetchall()
                kb = await app.state.kb_service.get(SimpleNamespace(org_id=org), UUID(kb_id))
            assert rows[0]["text"].endswith("42 phần trăm") is enabled
            assert rows[0]["locator"] == parsed.blocks[0].locator.to_json()
            obj = minio.get_object(PREVIEW_BUCKET, f"{org}/{kb_id}/{file_id}.json")
            try:
                preview = json.loads(obj.read())
            finally:
                obj.close()
                obj.release_conn()
            assert ("42 phần trăm" in json.dumps(preview, ensure_ascii=False)) is enabled
            points, _ = await qdrant.scroll(
                kb.collection_name, scroll_filter=tenant_filter(org, kb.id), with_payload=True, limit=100
            )
            assert points and all(p.payload["org_id"] == org for p in points)
            assert any("42 phần trăm" in str(p.payload) for p in points) is enabled
            answer = await search_service_for(
                pool, qdrant, tmp_path, registry_for(pool), rerank_enabled=False
            ).search(org, kb, "Doanh thu tăng 42 phần trăm", SearchFilters())
            blocks = [block for result in answer.results for block in result.blocks]
            assert blocks
            assert any("42 phần trăm" in block.text for block in blocks) is enabled
            assert blocks[0].locator == parsed.blocks[0].locator.to_json()
    resolve.assert_awaited_once()
    assert list((tmp_path / "work").iterdir()) == []


async def test_describe_images_migration_up_down_on_throwaway_database(postgres_url):
    def check():
        # This fixture owns a testcontainer; never migrate down a shared dev database.
        migrate_up(postgres_url)
        with psycopg.connect(postgres_url, autocommit=True) as conn:
            assert conn.execute(
                "SELECT column_default FROM information_schema.columns "
                "WHERE table_name='knowledge_bases' AND column_name='describe_images'"
            ).fetchone() == ("false",)
        newer = [m.version for m in load_migrations() if m.version >= 8]
        assert migrate_down(postgres_url, len(newer)) == list(reversed(newer))
        with psycopg.connect(postgres_url, autocommit=True) as conn:
            assert conn.execute(
                "SELECT count(*) FROM information_schema.columns "
                "WHERE table_name='knowledge_bases' AND column_name='describe_images'"
            ).fetchone() == (0,)
        assert migrate_up(postgres_url) == newer

    await asyncio.to_thread(check)


async def test_standalone_png_flows_through_parse_vision_and_index(
    pool, minio_config, minio, qdrant, tmp_path
):
    import io

    from PIL import Image

    content = io.BytesIO()
    Image.new("RGB", (10, 20)).save(content, format="PNG")
    org = "standalone-image"
    async with api_client(pool, minio_config=minio_config) as (client, app):
        await seed_dev_registry(app.state.registry_service)
        response = await client.put(
            f"/v1/orgs/{org}",
            headers=bearer(org, "org:provision"),
            json={"name": org, "externalParsing": False, "settingsVersion": 1},
        )
        assert response.status_code == 200
        created = await client.post(
            "/v1/knowledge-bases",
            headers=bearer(org, "kb:write"),
            json={"name": "Images", "describeImages": True},
        )
        kb_id = created.json()["data"]["id"]
        stored = await upload(client, org, kb_id, "tiny.png", content.getvalue(), REQUEST_ID)
        file_id = stored.json()["data"]["id"]
        pipeline = pipeline_for(pool, minio, qdrant, tmp_path)
        vision = SimpleNamespace(describe=AsyncMock(return_value="Synthetic figure description"))
        pipeline._indexing = replace(
            pipeline._indexing,
            figures=FigureStage(
                vision, AsyncMock(return_value=_handle()), FigureConfig(True, False, 150, 0.02, 2.0)
            ),
        )
        await pipeline.run(IngestJob(org, UUID(kb_id), UUID(file_id), 1, REQUEST_ID))
        async with pool.connection() as conn:
            row = await (
                await conn.execute(b"SELECT text, locator FROM doc_blocks WHERE file_id = %s", (file_id,))
            ).fetchone()
        assert row["text"] == "Synthetic figure description"
        assert row["locator"] == {"kind": "pdf_bbox", "page": 1, "bbox": [0, 0, 10, 20]}
        vision.describe.assert_awaited_once()
