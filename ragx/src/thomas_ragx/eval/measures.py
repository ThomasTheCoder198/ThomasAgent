from dataclasses import dataclass
from typing import Any, Final, Protocol
from uuid import UUID

CENTS_PER_USD: Final = 100.0
FLOAT32_BYTES: Final = 4
UNIT_USD_PER_PAGE: Final = "usd/page"
UNIT_SECONDS_PER_PAGE: Final = "s/page"
UNIT_BYTES_PER_CHUNK: Final = "bytes/chunk"


@dataclass(frozen=True)
class DocParse:
    """What ingest recorded about one document (its parse span and preview page count)."""

    sha256: str
    pages: int
    datalab: bool
    datalab_cents: float | None
    parse_seconds: float


@dataclass(frozen=True)
class CollectionInfo:
    points_count: int
    dims: int


class MeasureSource(Protocol):
    async def documents(self, kb_id: UUID) -> list[DocParse]: ...

    async def collection(self, kb_id: UUID) -> CollectionInfo: ...


def _measure(value: float, unit: str, n: int, ids: list[str], unpriced: int) -> dict[str, Any]:
    return {"value": value, "unit": unit, "n": n, "ids": ids, "unpriced": unpriced}


async def build_measures(source: MeasureSource, kb_id: UUID) -> dict[str, Any]:
    """Measure metrics of the eval KB (index R19); the sorted document `ids` pair two reports."""
    docs = await source.documents(kb_id)
    pages = sum(d.pages for d in docs)
    if pages <= 0:
        raise ValueError("measures need documents with pages")
    collection = await source.collection(kb_id)
    if collection.points_count <= 0:
        raise ValueError("measures need a collection with points")
    ids = sorted(d.sha256 for d in docs)
    unpriced = sum(d.datalab and d.datalab_cents is None for d in docs)
    cents = sum(d.datalab_cents or 0.0 for d in docs if d.datalab)
    return {
        "parseCostUsdPerPage": _measure(
            cents / CENTS_PER_USD / pages, UNIT_USD_PER_PAGE, pages, ids, unpriced
        ),
        "ingestSecondsPerPage": _measure(
            sum(d.parse_seconds for d in docs) / pages, UNIT_SECONDS_PER_PAGE, pages, ids, 0
        ),
        "vectorStorageBytesPerChunk": _measure(
            collection.dims * FLOAT32_BYTES, UNIT_BYTES_PER_CHUNK, collection.points_count, ids, 0
        ),
    }
