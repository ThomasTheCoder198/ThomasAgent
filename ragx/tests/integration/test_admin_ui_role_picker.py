import re
from decimal import Decimal

import pytest

from tests.integration.fakes import FakeLister
from tests.integration.test_admin_ui import _role_section
from tests.integration.test_admin_ui_registry import _admin, _keyless
from thomas_ragx.db.pool import Pool
from thomas_ragx.registry.listing import ListedModel
from thomas_ragx.registry.model import Capability, ModelFacts, ProviderKind, Role

pytestmark = pytest.mark.integration
OPTION = re.compile(r"<option ([^>]*)>([^<]*)</option>")
ATTRIBUTE = re.compile(r'([\w-]+)="([^"]*)"')


def _chat(context: int | None, cost_in: str | None, cost_out: str | None) -> ModelFacts:
    return ModelFacts(
        frozenset({Capability.CHAT}),
        None,
        context,
        Decimal(cost_in) if cost_in is not None else None,
        Decimal(cost_out) if cost_out is not None else None,
    )


_form = _role_section


def _options(form: str) -> list[tuple[dict[str, str], str]]:
    return [(dict(ATTRIBUTE.findall(attrs)), text) for attrs, text in OPTION.findall(form)]


async def _page(pool: Pool, redis_url: str, models: list[str | ListedModel]) -> tuple[str, str]:
    async with _admin(pool, redis_url, FakeLister(models)) as (client, registry, _):
        await registry.sync_models(await _keyless(registry, ProviderKind.OPENROUTER, "OpenRouter"))
        listed = {model.name: model for model in await registry.list_models()}
        await registry.assign_role(Role.CHAT_FAST, listed["acme/zeta"].id)
        page = await client.get("/ui/roles")
        vi = await client.get("/ui/roles", headers={"accept-language": "vi"})
    return page.text, vi.text


MODELS: list[str | ListedModel] = [
    ListedModel("acme/zeta", _chat(None, None, None)),
    ListedModel("acme/flash", _chat(128000, "0.0000001", "0.0000004")),
    ListedModel("acme/alpha:free", _chat(8192, "0", "0")),
    ListedModel(
        "acme/embed",
        ModelFacts(frozenset({Capability.EMBEDDING}), 1024, 8192, Decimal("0.00000002"), Decimal(0)),
    ),
]


async def test_roles_render_a_combobox_over_the_plain_select(pool: Pool, redis_url: str) -> None:
    page, _ = await _page(pool, redis_url, MODELS)
    form = _form(page, "chat.fast")
    assert "data-combobox" in form
    # The select stays for no-JS submit: the combobox enhances it rather than replacing it.
    assert re.search(r'<select[^>]*name="model_chat.fast"', form)
    assert "data-empty" in form


async def test_options_list_the_assigned_model_first_then_by_name(pool: Pool, redis_url: str) -> None:
    page, _ = await _page(pool, redis_url, MODELS)
    names = [text for _, text in _options(_form(page, "chat.fast"))]
    assert names == ["Not assigned", "acme/zeta", "acme/alpha:free", "acme/flash"]


async def test_options_carry_compact_facts_and_a_free_tag(pool: Pool, redis_url: str) -> None:
    page, _ = await _page(pool, redis_url, MODELS)
    by_name = {text: attrs for attrs, text in _options(_form(page, "chat.fast"))}
    assert by_name["acme/flash"]["data-facts"] == "128k tokens · $0.1 in · $0.4 out per 1M"
    assert "data-free" not in by_name["acme/flash"]
    assert by_name["acme/alpha:free"]["data-free"] == "true"
    assert by_name["acme/alpha:free"]["data-facts"] == "8.2k tokens"
    assert "data-free" not in by_name["acme/zeta"]
    assert by_name["acme/zeta"].get("data-facts", "") == ""
    assert "selected" in _form(page, "chat.fast").split(">acme/zeta<")[0].rsplit("<option", 1)[1]


async def test_embedding_options_show_dims_in_the_name_and_facts_translate(
    pool: Pool, redis_url: str
) -> None:
    page, vi = await _page(pool, redis_url, MODELS)
    ((attrs, text),) = [o for o in _options(_form(page, "embedding")) if o[0].get("value")]
    assert "1024" in text
    assert "data-free" not in attrs  # the output price is 0 but the input price is not
    flash_vi = {t: a for a, t in _options(_form(vi, "chat.fast"))}["acme/flash"]
    assert "token" in flash_vi["data-facts"]
    assert "mỗi 1M" in flash_vi["data-facts"]
    assert 'data-empty="Không có model khớp"' in vi
    assert 'data-empty="No model matches"' in page
