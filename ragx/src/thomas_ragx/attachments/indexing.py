import asyncio
from typing import Any
from uuid import UUID

from thomas_ragx.ingest.indexing import Indexing
from thomas_ragx.ingest.outline import build_outline
from thomas_ragx.kb.model import collection_name_for
from thomas_ragx.parsing.model import ParsedDocument
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.model import Role
from thomas_ragx.retrieval.qdrant_store import PointOwner, build_point
from thomas_ragx.retrieval.search_service import ModelSource


class AttachmentIndexer:
    def __init__(self, indexing: Indexing, models: ModelSource) -> None:
        self._indexing = indexing
        self._models = models

    async def index(self, row: dict[str, Any], document: ParsedDocument) -> tuple[UUID, int]:
        model = await self._models.role_handle(Role.EMBEDDING)
        dims = model.record.embedding_dims
        if dims is None:
            raise AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)
        stages = self._indexing
        outline = build_outline(row["id"], 1, row["name"], document.blocks)
        chunks = stages.chunker.chunk(row["id"], 1, row["name"], document.blocks, outline)
        vectors = await stages.embedder.embed(model, dims, [chunk.embed_text for chunk in chunks])
        sparse = await asyncio.to_thread(stages.sparse.encode_passages, [chunk.text for chunk in chunks])
        points = []
        for chunk, dense, lexical in zip(chunks, vectors.vectors, sparse, strict=True):
            # An attachment belongs to a conversation, not a KB: the placeholder kb_id is removed below.
            point = build_point(
                PointOwner(row["org_id"], UUID(int=0), row["id"], 1),
                chunk,
                dense,
                lexical,
                row["name"],
                row["extension"].lstrip("."),
                row["created_at"],
            )
            payload = point.payload or {}
            del payload["kb_id"]
            payload.update(conversation_id=str(row["conversation_id"]), attachment_id=str(row["id"]))
            points.append(point)
        name = collection_name_for(model.record.id, dims)
        await stages.store.ensure_collection(name, dims)
        await stages.store.ensure_conversation_index(name)
        await stages.store.replace_attachment_points(
            name, row["org_id"], str(row["conversation_id"]), row["id"], points
        )

        return model.record.id, dims

    async def delete(self, row: dict[str, Any]) -> None:
        await self._indexing.store.delete_attachment_all_collections(
            row["org_id"], str(row["conversation_id"]), row["id"]
        )
