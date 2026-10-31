from collections.abc import Sequence

import pytest

from tests.rag_fakes import HashEmbedder
from thomas_ragx.db.pool import Pool
from thomas_ragx.ingest.embedding_cache import CachedEmbedder
from thomas_ragx.platform.config import Config
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.dev_seed import seed_dev_registry
from thomas_ragx.registry.factory import create_registry_service
from thomas_ragx.registry.model import ModelHandle

pytestmark = pytest.mark.integration


async def _handle(pool: Pool):  # type: ignore[no-untyped-def]
    service = create_registry_service(Config(minio_access_key="a", minio_secret_key="s"), pool)
    model = await seed_dev_registry(service)
    return await service.model_handle(model.id), model.embedding_dims


async def test_cached_embedder_embeds_each_text_once_per_model(pool: Pool) -> None:
    handle, dims = await _handle(pool)
    fake = HashEmbedder(dims)
    cache = CachedEmbedder(pool, fake, batch_size=2)
    first = await cache.embed(handle, dims, ["a b", "c d", "e f"])
    second = await cache.embed(handle, dims, ["c d", "a b", "g h"])
    assert (first.hits, first.misses, second.hits, second.misses) == (0, 3, 2, 1)
    assert fake.calls == [["a b", "c d"], ["e f"], ["g h"]]  # batches of two, cache hits skipped
    assert second.vectors[1] == pytest.approx(first.vectors[0], rel=1e-6)  # float32 round trip


async def test_dims_mismatch_is_a_non_retryable_ingest_error(pool: Pool) -> None:
    handle, dims = await _handle(pool)
    cache = CachedEmbedder(pool, HashEmbedder(dims, vector_length=dims - 1), batch_size=10)
    with pytest.raises(AppError) as caught:
        await cache.embed(handle, dims, ["x"])
    assert caught.value.code is ErrorCode.INGEST_EMBEDDING_MISMATCH and not caught.value.retryable()


async def test_provider_vector_count_mismatch_is_a_catalog_error(pool: Pool) -> None:
    handle, dims = await _handle(pool)

    class MissingVectors:
        async def embed(self, model: ModelHandle, texts: Sequence[str]) -> list[list[float]]:
            return []

    with pytest.raises(AppError) as caught:
        await CachedEmbedder(pool, MissingVectors(), batch_size=2).embed(handle, dims, ["missing result"])
    assert caught.value.code is ErrorCode.INGEST_EMBEDDING_MISMATCH


async def test_warm_cache_rejects_a_different_kb_dimension(pool: Pool) -> None:
    handle, dims = await _handle(pool)
    fake = HashEmbedder(dims)
    cache = CachedEmbedder(pool, fake, batch_size=2)
    await cache.embed(handle, dims, ["warm dimension"])
    with pytest.raises(AppError) as caught:
        await cache.embed(handle, dims - 1, ["warm dimension"])
    assert caught.value.code is ErrorCode.INGEST_EMBEDDING_MISMATCH
    assert not caught.value.retryable()
    # The key carries `dims`, so the warm row is no longer consulted: the provider is asked again and its
    # wrong-sized answer is what the guard rejects (a model that ignores `dimensions`).
    assert fake.calls == [["warm dimension"], ["warm dimension"]]


async def test_cache_separates_vectors_by_dims(pool: Pool) -> None:
    handle, dims = await _handle(pool)
    fake = HashEmbedder(dims)
    cache = CachedEmbedder(pool, fake, batch_size=100)
    full = await cache.embed(handle, dims, ["xin chào"])
    reduced = await cache.embed(handle, dims // 2, ["xin chào"], dimensions=dims // 2)
    assert len(full.vectors[0]) == dims and len(reduced.vectors[0]) == dims // 2
    assert (full.misses, reduced.misses) == (1, 1)  # not a hit, not INGEST_EMBEDDING_MISMATCH
    again = await cache.embed(handle, dims // 2, ["xin chào"], dimensions=dims // 2)
    assert again.hits == 1
    assert fake.dimensions == [None, dims // 2]  # `dimensions` is sent only for the reduced KB


async def test_a_second_org_hits_the_cache_but_never_sees_the_first_orgs_chunk_text(pool: Pool) -> None:
    handle, dims = await _handle(pool)
    cache = CachedEmbedder(pool, HashEmbedder(dims), batch_size=100)
    await cache.embed(handle, dims, ["Điều 5. Nghỉ phép 12 ngày"])  # org A's ingest
    second = await cache.embed(handle, dims, ["Điều 5. Nghỉ phép 12 ngày"])  # org B's ingest of the same text
    assert second.hits == 1 and second.misses == 0
    async with pool.connection() as conn:
        rows = await (
            await conn.execute(
                b"SELECT column_name FROM information_schema.columns WHERE table_name = 'embedding_cache'"
            )
        ).fetchall()
    assert {row["column_name"] for row in rows} == {
        "model_id",
        "content_sha256",
        "dims",
        "vector",
        "created_at",
    }


async def test_the_same_text_stored_under_two_dims_is_two_rows(pool: Pool) -> None:
    handle, dims = await _handle(pool)
    cache = CachedEmbedder(pool, HashEmbedder(dims), batch_size=100)
    await cache.embed(handle, dims, ["một văn bản"])
    await cache.embed(handle, dims // 2, ["một văn bản"], dimensions=dims // 2)
    async with pool.connection() as conn:
        rows = await (
            await conn.execute(
                b"SELECT dims FROM embedding_cache WHERE model_id = %s ORDER BY dims", (handle.record.id,)
            )
        ).fetchall()
    assert [row["dims"] for row in rows] == [dims // 2, dims]
