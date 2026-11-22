from uuid import UUID

import pytest

from tests.integration.api_client import api_client
from tests.integration.ingest_support import pipeline_for
from tests.integration.test_attachments_api import CV, ORG, headers, presign
from tests.integration.test_kb_api import _provision
from thomas_ragx.ingest.job import IngestJob
from thomas_ragx.kb.storage import RAW_BUCKET, raw_key

pytestmark = pytest.mark.integration


async def test_copy_to_kb_creates_a_pending_kb_file_and_ingests(pool, minio, minio_config, qdrant, tmp_path):
    async with api_client(pool, minio_config=minio_config) as (client, app):
        org = await _provision(client, app, ORG)
        kb = org["defaultKbId"]
        aid = await presign(client)
        await client.post(f"/v1/attachments/{aid}/confirm", headers=headers())
        await app.state.attachment_service.extract(UUID(aid), org_id=ORG)
        saved = await client.post(f"/v1/attachments/{aid}/copy-to-kb", headers=headers("kb:write", kb=kb))
        assert saved.status_code == 202, saved.text
        file = saved.json()["data"]
        assert file["status"] == "pending"
        assert minio.stat_object(RAW_BUCKET, raw_key(ORG, kb, file["id"])).size == len(b"Hello attachment")
        await pipeline_for(pool, minio, qdrant, tmp_path).run(
            IngestJob(ORG, UUID(kb), UUID(file["id"]), file["version"], headers()["X-Request-Id"])
        )
        async with pool.connection() as conn:
            row = await (
                await conn.execute("SELECT status FROM kb_files WHERE id=%s", (file["id"],))
            ).fetchone()
        assert row["status"] in ("ready", "degraded")
        duplicate = await client.post(f"/v1/attachments/{aid}/copy-to-kb", headers=headers("kb:write", kb=kb))
        assert duplicate.status_code == 202, duplicate.text
        assert duplicate.json()["data"]["id"] == file["id"]
        for cv, claim in [(None, kb), (CV, None)]:
            denied = await client.post(
                f"/v1/attachments/{aid}/copy-to-kb", headers=headers("kb:write", cv=cv, kb=claim)
            )
            assert denied.status_code == 403
