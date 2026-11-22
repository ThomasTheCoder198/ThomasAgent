import asyncio
from collections.abc import Sequence
from pathlib import Path
from typing import Any
from uuid import UUID

import litellm
import psycopg
import pytest
from minio import Minio
from qdrant_client import AsyncQdrantClient

from tests.integration.api_client import api_client, bearer, upload
from tests.integration.ingest_support import pipeline_for
from tests.integration.search_support import registry_for, search_service_for
from thomas_ragx.auth.caller import SCOPE_KB_WRITE, Caller
from thomas_ragx.db.migrate import load_migrations, migrate_down, migrate_up
from thomas_ragx.db.pool import Pool
from thomas_ragx.ingest.job import IngestJob
from thomas_ragx.kb import repository as kbs
from thomas_ragx.kb.model import KnowledgeBase
from thomas_ragx.kb.service import KnowledgeBaseService
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.dev_seed import seed_dev_registry
from thomas_ragx.registry.model import Capability, ModelHandle, ModelRecord, ProviderAccess, Role
from thomas_ragx.registry.service import LLMProviderService
from thomas_ragx.retrieval.search_service import SearchFilters

pytestmark = pytest.mark.integration
ORG = "org-dims"
NATIVE = 3072
REDUCED = 1536
DIMENSION_MIGRATIONS = (10, 11)
REQUEST_ID = "req_5b1f0c2e-1d4a-4b7e-8f21-0c6d5e4a3b99"
TEXT = "# Nghỉ phép\n\nĐiều 5. Nghỉ phép 12 ngày mỗi năm.\n".encode()
CALLER = Caller(ORG, SCOPE_KB_WRITE, None, REQUEST_ID, "jti-dims")


class SizedEmbedder:
    """Returns `dimensions` floats when asked and the native size otherwise, like an MRL provider."""

    def __init__(self, native: int = NATIVE, honours: bool = True) -> None:
        self.native = native
        self.honours = honours
        self.dimensions: list[int | None] = []
        self.calls: list[list[str]] = []
        self.last_vector: list[float] = []

    async def embed(
        self, model: ModelHandle, texts: Sequence[str], *, dimensions: int | None = None
    ) -> list[list[float]]:
        self.dimensions.append(dimensions)
        self.calls.append(list(texts))
        size = dimensions if dimensions and self.honours else self.native
        vectors = [[(i + 1) / size] * size for i in range(len(texts))]
        self.last_vector = vectors[-1]
        return vectors


class FakeProbe:
    def __init__(self, honours: bool = True, error: AppError | None = None) -> None:
        self.honours = honours
        self.error = error
        self.calls: list[int] = []

    async def probe_embedding_dimensions(
        self, access: ProviderAccess, model: ModelRecord, dimensions: int
    ) -> int:
        self.calls.append(dimensions)
        if self.error is not None:
            raise self.error
        return dimensions if self.honours else NATIVE


async def _registry_with_native_model(pool: Pool) -> tuple[LLMProviderService, ModelRecord]:
    registry = registry_for(pool)
    seeded = await seed_dev_registry(registry)
    model = await registry.add_manual_model(
        seeded.provider_id, "embed-3072", frozenset({Capability.EMBEDDING}), NATIVE, None
    )
    await registry.assign_role(Role.EMBEDDING, model.id)
    return registry, model


async def _service(
    pool: Pool, probe: FakeProbe | None = None, *, enabled: bool = True
) -> tuple[KnowledgeBaseService, FakeProbe, ModelRecord]:
    registry, model = await _registry_with_native_model(pool)
    probe = probe or FakeProbe()
    service = KnowledgeBaseService(
        pool, registry, probe=probe, dims_override_enabled=enabled, page_default_limit=100, page_max_limit=100
    )
    async with pool.connection() as conn, conn.transaction():
        await kbs.upsert_org(conn, ORG, "Dims", False, 1)
    return service, probe, model


async def test_kb_create_with_reduced_dimensions_uses_its_own_collection_and_snapshot(pool: Pool) -> None:
    service, probe, model = await _service(pool)
    native = await service.create(CALLER, "native")
    reduced = await service.create(CALLER, "reduced", embedding_dimensions=REDUCED)
    assert native.embedding_dims == NATIVE and reduced.embedding_dims == REDUCED
    assert native.embedding_dimensions_requested is None and reduced.embedding_dimensions_requested == REDUCED
    assert reduced.collection_name != native.collection_name
    assert reduced.collection_name == f"kb_{model.id.hex}_{REDUCED}"
    assert probe.calls == [REDUCED]  # only the reduced KB probes the provider


async def test_kb_create_is_refused_when_the_model_ignores_dimensions(pool: Pool) -> None:
    service, _, _ = await _service(pool, FakeProbe(error=AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)))
    with pytest.raises(AppError) as err:
        await service.create(CALLER, "reduced", embedding_dimensions=REDUCED)
    assert err.value.code is ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH
    assert [kb.name for kb in (await service.list_page(CALLER, None, None))[0]] == []


async def test_kb_create_is_refused_when_the_probe_returns_another_length(pool: Pool) -> None:
    service, _, _ = await _service(pool, FakeProbe(honours=False))
    with pytest.raises(AppError) as err:
        await service.create(CALLER, "reduced", embedding_dimensions=REDUCED)
    assert err.value.code is ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH


@pytest.mark.parametrize("requested", [NATIVE + 1, 5000])
async def test_kb_create_refuses_dimensions_above_the_native_size_without_a_provider_call(
    pool: Pool, requested: int
) -> None:
    service, probe, _ = await _service(pool)
    with pytest.raises(AppError) as err:
        await service.create(CALLER, "bigger", embedding_dimensions=requested)
    assert err.value.code is ErrorCode.VALIDATION_FAILED
    assert probe.calls == []


async def test_dimensions_equal_to_the_native_size_mean_native(pool: Pool) -> None:
    service, probe, _ = await _service(pool)
    kb = await service.create(CALLER, "same", embedding_dimensions=NATIVE)
    assert kb.embedding_dims == NATIVE and kb.embedding_dimensions_requested is None
    assert probe.calls == []


async def test_override_switch_off_ignores_the_requested_dimensions(pool: Pool) -> None:
    service, probe, _ = await _service(pool, enabled=False)
    kb = await service.create(CALLER, "x", embedding_dimensions=REDUCED)
    assert kb.embedding_dims == NATIVE and kb.embedding_dimensions_requested is None
    assert probe.calls == []


async def test_api_create_validates_dimensions_and_reports_the_snapshot(
    pool: Pool, monkeypatch: pytest.MonkeyPatch
) -> None:
    async def provider(**kwargs: Any) -> Any:
        size = kwargs.get("dimensions") or NATIVE
        return type("R", (), {"data": [{"embedding": [0.1] * size, "index": 0}], "usage": None})

    monkeypatch.setattr(litellm, "aembedding", provider)
    registry, _ = await _registry_with_native_model(pool)
    async with api_client(pool, embedding_dims_override_enabled=True) as (client, _):
        provision = await client.put(
            f"/v1/orgs/{ORG}",
            json={"name": "Dims", "externalParsing": False, "settingsVersion": 1},
            headers=bearer(ORG, "org:provision"),
        )
        assert provision.status_code == 200, provision.text
        ok = await client.post(
            "/v1/knowledge-bases",
            json={"name": "reduced", "embeddingDimensions": REDUCED},
            headers=bearer(ORG, "kb:write"),
        )
        too_big = await client.post(
            "/v1/knowledge-bases",
            json={"name": "bigger", "embeddingDimensions": 5000},
            headers=bearer(ORG, "kb:write"),
        )
        zero = await client.post(
            "/v1/knowledge-bases",
            json={"name": "zero", "embeddingDimensions": 0},
            headers=bearer(ORG, "kb:write"),
        )
    assert ok.status_code == 201 and ok.json()["data"]["embeddingDims"] == REDUCED
    assert too_big.status_code == 400 and too_big.json()["error"]["code"] == "VALIDATION_FAILED"
    assert zero.status_code == 400
    assert registry is not None


async def test_search_embeds_the_query_with_the_kbs_dimensions(
    pool: Pool, qdrant: AsyncQdrantClient, tmp_path: Path
) -> None:
    service, _, _ = await _service(pool)
    reduced = await service.create(CALLER, "reduced", embedding_dimensions=REDUCED)
    native = await service.create(CALLER, "native")
    embedder = SizedEmbedder()
    search = search_service_for(pool, qdrant, tmp_path, registry_for(pool), embedder=embedder)
    await search._store.ensure_collection(reduced.collection_name, REDUCED)
    await search._store.ensure_collection(native.collection_name, NATIVE)
    await search.search(ORG, reduced, "nghỉ phép", SearchFilters())
    assert embedder.dimensions[-1] == REDUCED and len(embedder.last_vector) == REDUCED
    await search.search(ORG, native, "nghỉ phép", SearchFilters())
    assert embedder.dimensions[-1] is None and len(embedder.last_vector) == NATIVE


async def _ingest(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
    embedder: SizedEmbedder,
    kb: KnowledgeBase,
) -> None:
    async with api_client(pool, minio_config=minio_config) as (client, _):
        stored = await upload(client, ORG, str(kb.id), "nghi-phep.md", TEXT, REQUEST_ID)
        assert stored.status_code == 200, stored.text
        file_id = UUID(stored.json()["data"]["id"])
        await pipeline_for(pool, minio, qdrant, tmp_path, embedder=embedder).run(
            IngestJob(ORG, kb.id, file_id, 1, REQUEST_ID)
        )


async def test_ingest_embeds_with_the_kbs_dimensions_and_the_cache_serves_the_second_kb(
    pool: Pool,
    minio_config: dict[str, Any],
    minio: Minio,
    qdrant: AsyncQdrantClient,
    tmp_path: Path,
) -> None:
    service, _, model = await _service(pool)
    first = await service.create(CALLER, "reduced one", embedding_dimensions=REDUCED)
    second = await service.create(CALLER, "reduced two", embedding_dimensions=REDUCED)
    native = await service.create(CALLER, "native")
    embedder = SizedEmbedder()
    await _ingest(pool, minio_config, minio, qdrant, tmp_path / "one", embedder, first)
    after_first = len(embedder.calls)
    await _ingest(pool, minio_config, minio, qdrant, tmp_path / "two", embedder, second)
    assert (
        after_first >= 1 and len(embedder.calls) == after_first
    )  # same text, model and dims: all cache hits
    await _ingest(pool, minio_config, minio, qdrant, tmp_path / "three", embedder, native)
    assert len(embedder.calls) > after_first  # native size is another cache key
    assert embedder.dimensions[:after_first] == [REDUCED] * after_first
    assert embedder.dimensions[after_first:] == [None] * (len(embedder.dimensions) - after_first)
    async with pool.connection() as conn:
        rows = await (
            await conn.execute(
                b"SELECT dims, count(*) AS n FROM embedding_cache WHERE model_id = %s GROUP BY dims",
                (model.id,),
            )
        ).fetchall()
    assert {row["dims"] for row in rows} == {REDUCED, NATIVE}
    info = await qdrant.get_collection(first.collection_name)
    assert info.config.params.vectors["dense"].size == REDUCED  # type: ignore[index]
    assert (await qdrant.get_collection(native.collection_name)).config.params.vectors["dense"].size == NATIVE  # type: ignore[index]
    assert first.collection_name == second.collection_name != native.collection_name


async def test_embedding_dimension_migrations_up_and_down_on_a_throwaway_database(postgres_url: str) -> None:
    def check() -> None:
        # This fixture owns a testcontainer; never migrate down a shared dev database.
        # Bound to the dimension migrations so later ones do not break the count. Those are
        # reverted first because migrate_down always reverts the newest applied migrations.
        versions = [m.version for m in load_migrations()]
        newer = [v for v in versions if v in DIMENSION_MIGRATIONS]
        later = [v for v in versions if v > max(DIMENSION_MIGRATIONS)]
        assert newer == list(DIMENSION_MIGRATIONS)
        migrate_up(postgres_url)
        assert migrate_down(postgres_url, len(later)) == list(reversed(later))
        with psycopg.connect(postgres_url, autocommit=True) as conn:
            conn.execute(b"DELETE FROM embedding_cache")
            conn.execute(
                b"INSERT INTO providers (id, kind, name, base_url) VALUES "
                b"('00000000-0000-0000-0000-0000000000a1', 'openai', 'p-mig', 'http://x') "
                b"ON CONFLICT DO NOTHING"
            )
            conn.execute(
                b"INSERT INTO models (id, provider_id, name, capabilities, source) VALUES "
                b"('00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-0000000000a1', "
                b"'m-mig', ARRAY['embedding'], 'manual') ON CONFLICT DO NOTHING"
            )
            conn.execute(
                b"INSERT INTO embedding_cache (model_id, content_sha256, dims, vector) VALUES "
                b"('00000000-0000-0000-0000-0000000000b1', 'h', 3072, 'x'), "
                b"('00000000-0000-0000-0000-0000000000b1', 'h', 1536, 'y')"
            )
        assert migrate_down(postgres_url, len(newer)) == list(reversed(newer))
        with psycopg.connect(postgres_url, autocommit=True) as conn:
            key = conn.execute(
                b"SELECT a.attname FROM pg_index i JOIN pg_attribute a ON a.attrelid = i.indrelid "
                b"AND a.attnum = ANY(i.indkey) WHERE i.indrelid = 'embedding_cache'::regclass "
                b"AND i.indisprimary ORDER BY a.attname"
            ).fetchall()
            assert [row[0] for row in key] == ["content_sha256", "model_id"]
            kept = conn.execute(b"SELECT dims FROM embedding_cache WHERE content_sha256 = 'h'").fetchall()
            assert kept == [(3072,)]  # the earliest row survives
            assert conn.execute(
                b"SELECT count(*) FROM information_schema.columns "
                b"WHERE table_name = 'knowledge_bases' AND column_name = 'embedding_dimensions_requested'"
            ).fetchone() == (0,)
        assert migrate_up(postgres_url) == [*newer, *later]
        with psycopg.connect(postgres_url, autocommit=True) as conn:
            assert conn.execute(
                b"SELECT is_nullable FROM information_schema.columns "
                b"WHERE table_name = 'knowledge_bases' AND column_name = 'embedding_dimensions_requested'"
            ).fetchone() == ("YES",)
            conn.execute(b"DELETE FROM embedding_cache")
            conn.execute(b"DELETE FROM models WHERE id = '00000000-0000-0000-0000-0000000000b1'")
            conn.execute(b"DELETE FROM providers WHERE id = '00000000-0000-0000-0000-0000000000a1'")

    await asyncio.to_thread(check)
