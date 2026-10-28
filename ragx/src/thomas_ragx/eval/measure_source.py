from datetime import datetime
from typing import Any, Final
from uuid import UUID

import httpx
from qdrant_client import AsyncQdrantClient

from thomas_ragx.db.pool import Pool
from thomas_ragx.eval.measures import CollectionInfo, DocParse
from thomas_ragx.kb import repository as kbs
from thomas_ragx.parsing.service import ATTR_COST, SPAN_DATALAB
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.retrieval.qdrant_store import DENSE_VECTOR, tenant_filter
from thomas_ragx.retrieval.search_service import SEARCHABLE_STATUSES

# Phoenix 20.19 REST: spans of a project, cursor paged (confirm against /openapi.json at 6.1-8).
ROUTE_PROJECT_SPANS: Final = "/v1/projects/{project}/spans"
SPAN_PAGE_LIMIT: Final = 1000
SPAN_INGEST_PARSE: Final = "rag.ingest.parse"
ATTR_FILE_ID: Final = "file_id"
ATTR_KB_ID: Final = "kb_id"


def _seconds(span: dict[str, Any]) -> float:
    return (
        datetime.fromisoformat(span["end_time"]) - datetime.fromisoformat(span["start_time"])
    ).total_seconds()


class StackMeasureSource:
    """Measure inputs of the eval KB: Postgres files, Phoenix parse spans, Qdrant vector size."""

    def __init__(
        self, pool: Pool, qdrant: AsyncQdrantClient, phoenix: httpx.AsyncClient, *, org_id: str, project: str
    ) -> None:
        self._pool = pool
        self._qdrant = qdrant
        self._phoenix = phoenix
        self._org_id = org_id
        self._project = project

    async def _spans(self) -> list[dict[str, Any]]:
        spans: list[dict[str, Any]] = []
        cursor: str | None = None
        while True:
            params: dict[str, Any] = {"limit": SPAN_PAGE_LIMIT}
            if cursor:
                params["cursor"] = cursor
            response = await self._phoenix.get(
                ROUTE_PROJECT_SPANS.format(project=self._project), params=params
            )
            response.raise_for_status()
            body = response.json()
            spans.extend(body["data"])
            cursor = body.get("next_cursor")
            if not cursor:
                return spans

    async def documents(self, kb_id: UUID) -> list[DocParse]:
        async with self._pool.connection() as conn:
            rows = await (
                await conn.execute(
                    b"SELECT id, sha256, coalesce(page_count, 0) AS pages FROM kb_files "
                    b"WHERE org_id = %s AND kb_id = %s AND deleted_at IS NULL AND status = ANY(%s)",
                    (self._org_id, kb_id, SEARCHABLE_STATUSES),
                )
            ).fetchall()
        spans = await self._spans()
        # The newest parse span of a file wins; its trace joins the Datalab spans.
        parse_of: dict[str, dict[str, Any]] = {}
        for span in spans:
            attributes = span.get("attributes") or {}
            if span["name"] == SPAN_INGEST_PARSE and attributes.get(ATTR_KB_ID) == str(kb_id):
                file_id = str(attributes.get(ATTR_FILE_ID))
                if file_id not in parse_of or span["start_time"] > parse_of[file_id]["start_time"]:
                    parse_of[file_id] = span
        datalab_by_trace: dict[str, list[dict[str, Any]]] = {}
        for span in spans:
            if span["name"] == SPAN_DATALAB:
                datalab_by_trace.setdefault(span["context"]["trace_id"], []).append(span)
        found = []
        for row in rows:
            parse = parse_of.get(str(row["id"]))
            if parse is None:
                raise ValueError(f"file {row['id']} has no {SPAN_INGEST_PARSE} span in Phoenix")
            datalab = datalab_by_trace.get(parse["context"]["trace_id"], [])
            costs = [(s.get("attributes") or {}).get(ATTR_COST) for s in datalab]
            priced = all(isinstance(c, (int, float)) for c in costs)
            found.append(
                DocParse(
                    sha256=str(row["sha256"]),
                    pages=int(row["pages"]),
                    datalab=bool(datalab),
                    datalab_cents=sum(float(c) for c in costs if c is not None)
                    if datalab and priced
                    else None,
                    parse_seconds=_seconds(parse),
                )
            )
        return found

    async def collection(self, kb_id: UUID) -> CollectionInfo:
        async with self._pool.connection() as conn:
            kb = await kbs.get_kb(conn, self._org_id, kb_id)
        if kb is None:
            raise AppError(ErrorCode.KB_NOT_FOUND)
        info = await self._qdrant.get_collection(kb.collection_name)
        vectors = info.config.params.vectors
        if not isinstance(vectors, dict) or DENSE_VECTOR not in vectors:
            raise ValueError(f"collection {kb.collection_name} has no {DENSE_VECTOR} vector")
        dims = vectors[DENSE_VECTOR].size
        # The collection is shared per embedding model; only this KB's points count.
        points = await self._qdrant.count(
            kb.collection_name, count_filter=tenant_filter(self._org_id, kb_id), exact=True
        )
        return CollectionInfo(points_count=points.count, dims=dims)
