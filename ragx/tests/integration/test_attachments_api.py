import base64
import json
from unittest.mock import AsyncMock
from uuid import uuid4

import pytest

from tests.integration.api_client import api_client, post_to_storage
from tests.integration.test_kb_api import _provision
from tests.tokens import mint
from thomas_ragx.db.migrate import migrate_down, migrate_up

pytestmark = pytest.mark.integration
ORG = "org-attachments"
CV = str(uuid4())


def headers(scope="attachment:write", cv=CV, kb=None):
    token = mint(ORG, scope, kb, **({"cv": cv} if cv else {}))
    claims = json.loads(base64.urlsafe_b64decode(token.split(".")[1] + "=="))
    return {"Authorization": "Bearer " + token, "X-Request-Id": claims["rid"]}


async def presign(client, name="note.txt", data=b"Hello attachment", cv=CV):
    response = await client.post(
        "/v1/attachments/uploads",
        json={"attachmentId": str(uuid4()), "name": name, "sizeBytes": len(data)},
        headers=headers(cv=cv),
    )
    assert response.status_code == 201, response.text
    ticket = response.json()["data"]
    posted = await post_to_storage(ticket, data, name)
    assert posted.status_code == 204, posted.text
    return ticket["attachment"]["id"]


async def test_upload_confirm_extract_inline(pool, minio, minio_config, tmp_path):
    async with api_client(pool, minio_config=minio_config) as (client, app):
        await _provision(client, app, ORG)
        attachment = await presign(client)
        confirmed = await client.post(f"/v1/attachments/{attachment}/confirm", headers=headers())
        assert confirmed.status_code == 200, confirmed.text
        assert confirmed.json()["data"]["status"] == "processing"
        await app.state.attachment_service.extract(__import__("uuid").UUID(attachment), org_id=ORG)
        content = await client.get(
            f"/v1/attachments/{attachment}/content", headers=headers("attachment:read")
        )
        assert content.status_code == 200, content.text
        assert content.json()["data"]["markdown"] == "Hello attachment"
        assert content.json()["data"]["mode"] == "inline"
        other = await client.get(
            f"/v1/attachments/{attachment}", headers=headers("attachment:read", str(uuid4()))
        )
        assert other.status_code == 404
        no_cv = await client.get(f"/v1/attachments/{attachment}", headers=headers("attachment:read", None))
        assert no_cv.status_code in (401, 403)


def test_attachment_migration_up_down(postgres_url):
    migrate_up(postgres_url)
    assert migrate_down(postgres_url, 2) == [15, 14]  # newest first; 14 is the one under test
    assert migrate_up(postgres_url) == [14, 15]


async def test_sweeper_removes_expired_attachment(pool, minio, minio_config):
    from datetime import timedelta

    from thomas_ragx.kb.storage import ATTACHMENT_BUCKET
    from thomas_ragx.worker.sweeper import Sweeper

    async with api_client(pool, minio_config=minio_config) as (client, app):
        await _provision(client, app, ORG)
        attachment = await presign(client)
        await client.post(f"/v1/attachments/{attachment}/confirm", headers=headers())
        await app.state.attachment_service.extract(__import__("uuid").UUID(attachment), org_id=ORG)
        async with pool.connection() as conn:
            await conn.execute("UPDATE chat_attachments SET expires_at=now()-interval '1 second'")
        sweep = Sweeper(pool, app.state.resources.storage, cutoff_age=timedelta(hours=1), interval_seconds=1)
        await sweep.sweep_once()
        async with pool.connection() as conn:
            assert await (await conn.execute("SELECT id FROM chat_attachments")).fetchone() is None
        assert not list(minio.list_objects(ATTACHMENT_BUCKET, recursive=True))


async def test_org_purge_removes_attachment_bucket_prefix(pool, minio, minio_config):
    from thomas_ragx.kb.storage import ATTACHMENT_BUCKET
    from thomas_ragx.worker.handlers import PurgeHandler

    async with api_client(pool, minio_config=minio_config) as (client, app):
        await _provision(client, app, ORG)
        await presign(client)
        async with pool.connection() as conn:
            await conn.execute("UPDATE knowledge_bases SET deleted_at=now() WHERE org_id=%s", (ORG,))
        store = AsyncMock()
        purge = PurgeHandler(pool, app.state.resources.storage, store)
        await purge._purge_org(ORG)
        assert not list(minio.list_objects(ATTACHMENT_BUCKET, recursive=True))
        async with pool.connection() as conn:
            assert await (await conn.execute("SELECT id FROM chat_attachments")).fetchone() is None
