from typing import Any

import httpx
import pytest

from tests.integration.api_client import api_client, bearer
from thomas_ragx.db.pool import Pool
from thomas_ragx.registry.dev_seed import seed_dev_registry

pytestmark = pytest.mark.integration
ORG = "org-pages"
NAMES = ["Beta", "Alpha", "Gamma"]


async def _provision(client: httpx.AsyncClient, app: Any) -> None:
    await seed_dev_registry(app.state.registry_service)
    body = {"name": "Pages", "externalParsing": False, "settingsVersion": 1}
    response = await client.put(f"/v1/orgs/{ORG}", json=body, headers=bearer(ORG, "org:provision"))
    assert response.status_code == 200, response.text
    for name in NAMES:
        created = await client.post(
            "/v1/knowledge-bases", json={"name": name}, headers=bearer(ORG, "kb:write")
        )
        assert created.status_code == 201, created.text


async def test_kb_list_pages_with_a_cursor_and_defaults_to_the_whole_list(pool: Pool) -> None:
    read = bearer(ORG, "kb:read")
    async with api_client(pool) as (client, app):
        await _provision(client, app)
        whole = await client.get("/v1/knowledge-bases", headers=read)
        first = await client.get("/v1/knowledge-bases?limit=2", headers=read)
        cursor = first.json()["meta"]["page"]["cursor"]
        second = await client.get(f"/v1/knowledge-bases?limit=2&cursor={cursor}", headers=read)
        bad_limit = await client.get("/v1/knowledge-bases?limit=0", headers=read)
        bad_cursor = await client.get("/v1/knowledge-bases?cursor=nope", headers=read)
    everyone = [kb["name"] for kb in whole.json()["data"]]
    assert whole.json()["meta"]["page"]["cursor"] is None
    assert len(everyone) == len(NAMES) + 1  # the org's default KB comes first
    paged = [kb["name"] for kb in first.json()["data"] + second.json()["data"]]
    assert paged == everyone
    assert len(first.json()["data"]) == 2 and second.json()["meta"]["page"]["cursor"] is None
    assert (bad_limit.status_code, bad_cursor.status_code) == (400, 400)
