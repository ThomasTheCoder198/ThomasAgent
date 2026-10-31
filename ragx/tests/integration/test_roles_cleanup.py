import uuid
from urllib.parse import parse_qs, urlsplit

import psycopg
import pytest

from tests.integration.test_admin_ui_registry import _admin
from tests.integration.test_migrations import _fresh_database
from thomas_ragx.db.migrate import load_migrations, migrate_down, migrate_up
from thomas_ragx.db.pool import Pool

pytestmark = pytest.mark.integration


async def test_decision_role_is_rejected_by_admin(pool: Pool, redis_url: str) -> None:
    async with _admin(pool, redis_url) as (client, registry, token):
        page = await client.get("/ui/roles")
        assert 'value="decision"' not in page.text
        response = await client.post(
            "/ui/roles", data={"csrf_token": token, "role": "decision", "model_id": str(uuid.uuid4())}
        )
        assert response.status_code == 303
        query = parse_qs(urlsplit(response.headers["location"]).query)
        assert query["error"] == ["VALIDATION_FAILED"]
        assert query["field"] == ["role"]
        assert query["reason"] == ["INVALID"]
        assert all(model is None for model in (await registry.roles()).values())


def test_decision_role_migration_up_down(postgres_url: str) -> None:
    url = _fresh_database(postgres_url, "cleanup_decision_role")
    migrate_up(url)
    # Later migrations may follow 0009; roll back through them to reach it.
    newer = [m.version for m in load_migrations() if m.version >= 9]
    assert migrate_down(url, steps=len(newer)) == list(reversed(newer))
    provider, model = uuid.uuid4(), uuid.uuid4()
    with psycopg.connect(url) as conn:
        conn.execute(b"INSERT INTO providers (id, kind, name) VALUES (%s, 'openai', 'cleanup')", (provider,))
        conn.execute(
            b"INSERT INTO models (id, provider_id, name, source) VALUES (%s, %s, 'cleanup', 'manual')",
            (model, provider),
        )
        conn.execute(
            b"INSERT INTO model_roles (role, model_id) VALUES ('decision', %s), ('rerank', %s)",
            (model, model),
        )
    assert migrate_up(url) == newer
    with psycopg.connect(url) as conn:
        assert conn.execute(b"SELECT role FROM model_roles ORDER BY role").fetchall() == [("rerank",)]
    assert migrate_down(url, steps=len(newer)) == list(reversed(newer))
    with psycopg.connect(url) as conn:
        assert conn.execute(b"SELECT role FROM model_roles ORDER BY role").fetchall() == [("rerank",)]
    assert migrate_up(url) == newer
    assert newer[0] == 9
