import re
from uuid import UUID

import pytest

from tests.integration.fakes import FakeLister
from tests.integration.test_admin_ui_registry import _admin, _keyless
from tests.integration.test_admin_ui_role_picker import MODELS, _form
from thomas_ragx.db.pool import Pool
from thomas_ragx.registry.listing import ListedModel
from thomas_ragx.registry.model import Capability, ModelFacts, ProviderKind, Role
from thomas_ragx.registry.service import LLMProviderService

pytestmark = pytest.mark.integration
RERANKER = ListedModel("acme/rerank", ModelFacts(frozenset({Capability.RERANK}), None, None, None, None))
CATALOG: list[str | ListedModel] = [*MODELS, RERANKER]


async def _ids(registry: LLMProviderService) -> dict[str, UUID]:
    return {model.name: model.id for model in await registry.list_models()}


async def _assigned(registry: LLMProviderService) -> dict[Role, str | None]:
    return {role: (model.name if model else None) for role, model in (await registry.roles()).items()}


async def test_one_save_applies_every_changed_role(pool: Pool, redis_url: str) -> None:
    async with _admin(pool, redis_url, FakeLister(CATALOG)) as (client, registry, token):
        await registry.sync_models(await _keyless(registry, ProviderKind.OPENROUTER, "OpenRouter"))
        ids = await _ids(registry)
        saved = await client.post(
            "/ui/roles",
            data={
                "csrf_token": token,
                "model_chat.fast": str(ids["acme/flash"]),
                "model_rerank": str(ids["acme/rerank"]),
            },
            follow_redirects=False,
        )
        assigned = await _assigned(registry)
    assert saved.headers["location"] == "/ui/roles?notice=saved"
    assert assigned[Role.CHAT_FAST] == "acme/flash"
    assert assigned[Role.RERANK] == "acme/rerank"


async def test_an_unchanged_role_is_a_no_op_and_unassigned_clears(pool: Pool, redis_url: str) -> None:
    async with _admin(pool, redis_url, FakeLister(CATALOG)) as (client, registry, token):
        await registry.sync_models(await _keyless(registry, ProviderKind.OPENROUTER, "OpenRouter"))
        ids = await _ids(registry)
        await registry.assign_role(Role.CHAT_FAST, ids["acme/flash"])
        await registry.assign_role(Role.RERANK, ids["acme/rerank"])
        same = await client.post(
            "/ui/roles",
            data={
                "csrf_token": token,
                "model_chat.fast": str(ids["acme/flash"]),
                "model_rerank": str(ids["acme/rerank"]),
            },
            follow_redirects=False,
        )
        after_same = await _assigned(registry)
        cleared = await client.post(
            "/ui/roles",
            data={"csrf_token": token, "model_chat.fast": str(ids["acme/flash"]), "model_rerank": ""},
            follow_redirects=False,
        )
        after_clear = await _assigned(registry)
    assert same.headers["location"] == "/ui/roles?notice=saved"
    assert after_same[Role.CHAT_FAST] == "acme/flash" and after_same[Role.RERANK] == "acme/rerank"
    assert cleared.headers["location"] == "/ui/roles?notice=saved"
    assert after_clear[Role.CHAT_FAST] == "acme/flash" and after_clear[Role.RERANK] is None


async def test_one_failing_role_rolls_everything_back_and_keeps_the_selections(
    pool: Pool, redis_url: str
) -> None:
    async with _admin(pool, redis_url, FakeLister(CATALOG)) as (client, registry, token):
        await registry.sync_models(await _keyless(registry, ProviderKind.OPENROUTER, "OpenRouter"))
        ids = await _ids(registry)
        await registry.assign_role(Role.CHAT_FAST, ids["acme/zeta"])
        failed = await client.post(
            "/ui/roles",
            data={
                "csrf_token": token,
                "model_chat.fast": str(ids["acme/flash"]),
                # A chat-only model cannot fill the rerank role: the server check refuses it.
                "model_rerank": str(ids["acme/flash"]),
            },
            follow_redirects=False,
        )
        assigned = await _assigned(registry)
    assert failed.status_code >= 400
    assert assigned[Role.CHAT_FAST] == "acme/zeta"
    assert assigned[Role.RERANK] is None
    chat = _form(failed.text, "chat.fast")
    # The typed choice survives the re-render and the error sits by the role that failed.
    assert re.search(rf'value="{ids["acme/flash"]}"[^>]*selected', chat)
    assert "data-role-error" not in chat
    assert "data-role-error" in _form(failed.text, "rerank")


async def test_a_malformed_model_id_is_refused_before_anything_is_saved(pool: Pool, redis_url: str) -> None:
    async with _admin(pool, redis_url, FakeLister(CATALOG)) as (client, registry, token):
        await registry.sync_models(await _keyless(registry, ProviderKind.OPENROUTER, "OpenRouter"))
        ids = await _ids(registry)
        failed = await client.post(
            "/ui/roles",
            data={"csrf_token": token, "model_chat.fast": str(ids["acme/flash"]), "model_rerank": "nope"},
            follow_redirects=False,
        )
        assigned = await _assigned(registry)
    assert failed.status_code == 400
    assert assigned[Role.CHAT_FAST] is None


async def test_the_page_is_one_form_with_one_save_and_the_loaded_values(pool: Pool, redis_url: str) -> None:
    async with _admin(pool, redis_url, FakeLister(CATALOG)) as (client, registry, _):
        await registry.sync_models(await _keyless(registry, ProviderKind.OPENROUTER, "OpenRouter"))
        ids = await _ids(registry)
        await registry.assign_role(Role.CHAT_FAST, ids["acme/zeta"])
        page = (await client.get("/ui/roles")).text
    assert page.count('action="/ui/roles"') == 1
    assert page.count('type="submit"') >= 1 and page.count("data-roles-save") == 1
    assert f'data-initial="{ids["acme/zeta"]}"' in _form(page, "chat.fast")
    assert 'name="model_chat.fast"' in page
