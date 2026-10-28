from uuid import UUID

import pytest

from thomas_ragx.eval.measures import CollectionInfo, DocParse, build_measures

KB = UUID(int=1)


class _Source:  # a fake MeasureSource
    def __init__(self, docs, points=1000, dims=1536):
        self.docs, self.points, self.dims = docs, points, dims

    async def documents(self, kb_id):
        return self.docs

    async def collection(self, kb_id):
        return CollectionInfo(points_count=self.points, dims=self.dims)


@pytest.mark.asyncio
async def test_parse_cost_is_datalab_dollars_per_page_and_a_local_file_costs_zero():
    docs = [
        DocParse("a" * 64, pages=10, datalab=True, datalab_cents=50.0, parse_seconds=20.0),
        DocParse("b" * 64, pages=30, datalab=False, datalab_cents=None, parse_seconds=6.0),
    ]
    m = await build_measures(_Source(docs), KB)
    assert m["parseCostUsdPerPage"] == {
        "value": pytest.approx(0.5 / 40),
        "unit": "usd/page",
        "n": 40,
        "ids": ["a" * 64, "b" * 64],
        "unpriced": 0,
    }
    assert (
        m["ingestSecondsPerPage"]["value"] == pytest.approx(26.0 / 40)
        and m["ingestSecondsPerPage"]["unit"] == "s/page"
    )


@pytest.mark.asyncio
async def test_a_datalab_parse_without_a_cost_is_counted_unpriced():
    docs = [DocParse("a" * 64, pages=10, datalab=True, datalab_cents=None, parse_seconds=20.0)]
    assert (await build_measures(_Source(docs), KB))["parseCostUsdPerPage"]["unpriced"] == 1


@pytest.mark.asyncio
@pytest.mark.parametrize("dims, expected", [(3072, 12288), (1536, 6144)])
async def test_vector_storage_per_chunk_is_dims_times_four_bytes_and_n_is_the_points(dims, expected):
    m = await build_measures(_Source([DocParse("a" * 64, 5, True, 1.0, 2.0)], points=3400, dims=dims), KB)
    assert m["vectorStorageBytesPerChunk"] == {
        "value": expected,
        "unit": "bytes/chunk",
        "n": 3400,
        "ids": ["a" * 64],
        "unpriced": 0,
    }


@pytest.mark.asyncio
async def test_a_knowledge_base_without_pages_or_points_is_an_error():
    with pytest.raises(ValueError, match="pages"):
        await build_measures(_Source([]), KB)
    with pytest.raises(ValueError, match="points"):
        await build_measures(_Source([DocParse("a" * 64, 5, True, 1.0, 2.0)], points=0), KB)
