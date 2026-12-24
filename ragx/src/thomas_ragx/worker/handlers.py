import re
from typing import cast
from uuid import UUID

import structlog
from redis.asyncio import Redis

from thomas_ragx.attachments import repository as attachments
from thomas_ragx.attachments.model import FIELD_ATTACHMENT_ID
from thomas_ragx.db.outbox import (
    KNOWN_STREAMS,
    PAYLOAD_FILE_ID,
    PAYLOAD_KB_ID,
    PAYLOAD_KIND,
    PURGE_KIND_FILE,
    PURGE_KIND_KB,
    PURGE_KIND_ORG,
)
from thomas_ragx.db.pool import Pool
from thomas_ragx.ingest.embedding_cache import clear_cache
from thomas_ragx.ingest.job import IngestJob
from thomas_ragx.ingest.pipeline import IngestPipeline
from thomas_ragx.kb import file_repository as files
from thomas_ragx.kb import repository as kbs
from thomas_ragx.kb.storage import (
    ATTACHMENT_BUCKET,
    PREVIEW_BUCKET,
    RAW_BUCKET,
    ObjectStorage,
    kb_prefix,
    preview_key,
    raw_key,
)
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.providers import usage_repository
from thomas_ragx.retrieval.qdrant_store import QdrantStore
from thomas_ragx.worker.consumer import DEAD_LETTER_SUFFIX, StreamMessage
from thomas_ragx.worker.relay import FIELD_ORG_ID

log = structlog.get_logger(__name__)


def _uuid_field(message: StreamMessage, name: str) -> UUID:
    try:
        return UUID(str(message.payload[name]))
    except (KeyError, ValueError):
        raise AppError(ErrorCode.VALIDATION_FAILED) from None


def _catalog_code(code: str) -> str:
    # The DLQ also records exception type names; the file row only ever shows catalog codes.
    try:
        return ErrorCode(code).value
    except ValueError:
        return ErrorCode.INTERNAL_ERROR.value


class IngestDeadLetter:
    """After the last delivery the file is failed with a reason (spec §13), unless it already finished."""

    def __init__(self, pool: Pool) -> None:
        self._pool = pool

    async def __call__(self, message: StreamMessage, error_code: str) -> None:
        file_id = _uuid_field(message, PAYLOAD_FILE_ID)
        code = _catalog_code(error_code)
        async with self._pool.connection() as conn:
            marked = await files.mark_ingest_failed(conn, message.org_id, file_id, code)
        if marked:
            log.info("ingest marked failed", file_id=str(file_id), error_code=code)
        else:
            log.info("ingest dead letter ignored, file finished", file_id=str(file_id), error_code=code)


class AttachmentDeadLetter:
    """After the last delivery the attachment is failed with a reason, unless extraction already finished."""

    def __init__(self, pool: Pool) -> None:
        self._pool = pool

    async def __call__(self, message: StreamMessage, error_code: str) -> None:
        attachment_id = _uuid_field(message, FIELD_ATTACHMENT_ID)
        code = _catalog_code(error_code)
        async with self._pool.connection() as conn:
            marked = await attachments.fail_extraction(conn, message.org_id, attachment_id, code)
        event = "attachment marked failed" if marked else "attachment dead letter ignored, not processing"
        log.info(event, attachment_id=str(attachment_id), error_code=code)


class IngestHandler:
    def __init__(self, pipeline: IngestPipeline) -> None:
        self._pipeline = pipeline

    async def __call__(self, message: StreamMessage) -> None:
        await self._pipeline.run(IngestJob.from_message(message))


class DeletedOrgGuard:
    def __init__(self, pool: Pool) -> None:
        self._pool = pool

    async def __call__(self, org_id: str) -> bool:
        async with self._pool.connection() as conn:
            return await kbs.org_deleted(conn, org_id)


class PurgeHandler:
    def __init__(
        self,
        pool: Pool,
        storage: ObjectStorage,
        store: QdrantStore,
        redis: Redis | None = None,
        redis_batch_size: int = 1,
    ) -> None:
        self._pool = pool
        self._storage = storage
        self._store = store
        self._redis = redis
        self._redis_batch_size = redis_batch_size

    async def __call__(self, message: StreamMessage) -> None:
        kind = message.payload.get(PAYLOAD_KIND)
        if kind == PURGE_KIND_ORG:
            await self._purge_org(message.org_id)
            return
        kb_id = _uuid_field(message, PAYLOAD_KB_ID)
        if kind == PURGE_KIND_FILE:
            await self._purge_file(message.org_id, kb_id, _uuid_field(message, PAYLOAD_FILE_ID))
        elif kind == PURGE_KIND_KB:
            await self._purge_kb(message.org_id, kb_id)
        else:
            raise AppError(ErrorCode.VALIDATION_FAILED)

    async def _purge_file(self, org_id: str, kb_id: UUID, file_id: UUID) -> None:
        async with self._pool.connection() as conn, conn.transaction():
            collection = await kbs.lock_collection(conn, org_id, kb_id)
            if collection is not None:
                await self._store.delete_file_points(collection, org_id, kb_id, file_id)
            await self._storage.remove(RAW_BUCKET, raw_key(org_id, kb_id, file_id))
            await self._storage.remove(PREVIEW_BUCKET, preview_key(org_id, kb_id, file_id))
            await files.delete_file_row(conn, org_id, file_id)
        log.info("file purged", kb_id=str(kb_id), file_id=str(file_id))

    async def _purge_kb(self, org_id: str, kb_id: UUID) -> None:
        async with self._pool.connection() as conn, conn.transaction():
            collection = await kbs.lock_collection(conn, org_id, kb_id)
            if collection is not None:
                await self._store.delete_kb_points(collection, org_id, kb_id)
            await self._storage.remove_prefix(RAW_BUCKET, kb_prefix(org_id, kb_id))
            await self._storage.remove_prefix(PREVIEW_BUCKET, kb_prefix(org_id, kb_id))
            await kbs.delete_kb_row(conn, org_id, kb_id)
        log.info("knowledge base purged", kb_id=str(kb_id))

    async def _purge_org(self, org_id: str) -> None:
        while True:
            async with self._pool.connection() as conn:
                kb_id = await kbs.any_kb_id(conn, org_id)
            if kb_id is None:
                break
            await self._purge_kb(org_id, kb_id)
        await self._store.delete_org_points(org_id)
        # Presigned uploads and failed ingests may leave objects outside the surviving KB rows.
        await self._storage.remove_prefix(RAW_BUCKET, f"{org_id}/")
        await self._storage.remove_prefix(PREVIEW_BUCKET, f"{org_id}/")
        await self._storage.remove_prefix(ATTACHMENT_BUCKET, f"{org_id}/")
        await self._purge_org_redis(org_id)
        async with self._pool.connection() as conn, conn.transaction():
            await kbs.delete_org_jobs(conn, org_id)
            # Cache entries have no tenant attribution. Invalidating the shared derived cache leaves
            # other orgs' durable documents/vectors intact and avoids retaining this org's embeddings.
            await clear_cache(conn)
            await attachments.delete_org(conn, org_id)
            # The ledger has no FK to orgs, so it goes with the org explicitly; a KB or file purge keeps it.
            await usage_repository.delete_org(conn, org_id)
            await kbs.delete_org_row(conn, org_id)
        log.info("organization purged", org_id=org_id)

    async def _purge_org_redis(self, org_id: str) -> None:
        if self._redis is not None:
            for stream in KNOWN_STREAMS:
                for key in (stream, stream + DEAD_LETTER_SUFFIX):
                    cursor = "-"
                    while entries := cast(
                        list[tuple[str, dict[str, str]]],
                        await self._redis.xrange(key, min=cursor, count=self._redis_batch_size),
                    ):
                        for entry_id, fields in entries:
                            if fields.get(FIELD_ORG_ID) == org_id:
                                await self._redis.xdel(key, entry_id)
                        cursor = "(" + entries[-1][0]
            async for key in self._redis.scan_iter(match=f"*{org_id}*"):
                if org_id in re.split(r"[:/{}]", key):
                    await self._redis.unlink(key)
