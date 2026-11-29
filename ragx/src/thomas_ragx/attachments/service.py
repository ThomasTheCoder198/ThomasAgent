import tempfile
from pathlib import Path
from typing import Any
from uuid import UUID

from thomas_ragx.attachments import repository
from thomas_ragx.attachments.extract import ExtractResult, extract_document
from thomas_ragx.attachments.indexing import AttachmentIndexer
from thomas_ragx.attachments.model import (
    FIELD_ATTACHMENT_ID,
    MARKDOWN_CONTENT_TYPE,
    AttachmentMode,
    AttachmentStatus,
)
from thomas_ragx.auth.caller import Caller
from thomas_ragx.db.outbox import STREAM_ATTACHMENT_REQUESTED, enqueue_outbox
from thomas_ragx.db.pool import Pool
from thomas_ragx.kb.file_service import FileService
from thomas_ragx.kb.model import KbFile
from thomas_ragx.kb.presign import UrlSigner
from thomas_ragx.kb.service import require_org
from thomas_ragx.kb.storage import ATTACHMENT_BUCKET, MARKDOWN_SUFFIX, ObjectStorage, attachment_key
from thomas_ragx.kb.upload import content_type_for, normalize_file_name
from thomas_ragx.parsing.service import ParseService
from thomas_ragx.platform.config import Config
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.pagination import field_error
from thomas_ragx.platform.request_id import new_job_id


class AttachmentService:
    def __init__(
        self,
        pool: Pool,
        storage: ObjectStorage,
        signer: UrlSigner,
        parser: ParseService,
        config: Config,
        indexer: AttachmentIndexer,
        file_service: FileService | None = None,
    ) -> None:
        self._file_service = file_service
        self._indexer = indexer
        self._pool = pool
        self._storage = storage
        self._signer = signer
        self._parser = parser
        self._config = config

    async def get(self, caller: Caller, attachment_id: UUID) -> dict[str, Any]:
        if caller.conversation_id is None:
            raise AppError(ErrorCode.FORBIDDEN)
        async with self._pool.connection() as conn:
            row = await repository.get(conn, caller.org_id, caller.conversation_id, attachment_id)
        if row is None:
            raise AppError(ErrorCode.ATTACHMENT_NOT_FOUND)
        return row

    async def create_upload(
        self, caller: Caller, attachment_id: UUID, raw_name: str, size: int
    ) -> dict[str, Any]:
        if caller.conversation_id is None:
            raise AppError(ErrorCode.FORBIDDEN)
        name = normalize_file_name(raw_name, "name")
        content_type_for(name)
        if size < 1 or size > self._config.attachment_max_bytes:
            raise field_error(
                "sizeBytes", "too_large" if size > self._config.attachment_max_bytes else "empty"
            )
        async with self._pool.connection() as conn, conn.transaction():
            await require_org(conn, caller.org_id)
            await repository.insert(
                conn,
                caller.org_id,
                caller.conversation_id,
                attachment_id,
                name,
                Path(name).suffix.lower(),
                size,
                self._config.attachment_ttl,
            )
            row = await repository.get(conn, caller.org_id, caller.conversation_id, attachment_id)
            if row is None:
                raise AppError(ErrorCode.ATTACHMENT_NOT_FOUND)
            if (
                row["status"] != AttachmentStatus.UPLOADING
                or row["name"] != name
                or row["size_bytes"] != size
            ):
                raise AppError(ErrorCode.CONFLICT)
        expires = min(row["expires_at"], row["created_at"] + self._config.upload_url_ttl)
        post = self._signer.post_policy(ATTACHMENT_BUCKET, self.key(row), size, expires)
        return {
            "attachment": self.response(row),
            "upload": {"url": post.url, "fields": post.fields},
            "expiresAt": expires.isoformat(),
        }

    @staticmethod
    def key(row: dict[str, Any]) -> str:
        return attachment_key(row["org_id"], row["conversation_id"], row["id"])

    @staticmethod
    def response(row: dict[str, Any]) -> dict[str, Any]:
        return {
            "id": str(row["id"]),
            "conversationId": str(row["conversation_id"]),
            "name": row["name"],
            "mediaType": content_type_for(row["name"]),
            "sizeBytes": row["size_bytes"],
            "status": row["status"],
            "mode": row["mode"],
            "pageCount": row["page_count"],
            "errorCode": row["error_code"],
            "createdAt": row["created_at"].isoformat(),
            "expiresAt": row["expires_at"].isoformat(),
        }

    async def confirm(self, caller: Caller, attachment_id: UUID) -> dict[str, Any]:
        row = await self.get(caller, attachment_id)
        if row["status"] != AttachmentStatus.UPLOADING:
            return row
        key = self.key(row)
        if await self._storage.size_of(ATTACHMENT_BUCKET, key) != row["size_bytes"]:
            raise field_error("file", "SIZE_MISMATCH")
        sha = await self._storage.sha256_of(ATTACHMENT_BUCKET, key)
        if sha is None:
            raise field_error("file", "MISSING")
        async with self._pool.connection() as conn, conn.transaction():
            current = await repository.get(
                conn, caller.org_id, str(caller.conversation_id), attachment_id, lock=True
            )
            if current is None:
                raise AppError(ErrorCode.ATTACHMENT_NOT_FOUND)
            if current["status"] == AttachmentStatus.UPLOADING:
                await conn.execute(
                    b"UPDATE chat_attachments SET status='processing',sha256=%s,updated_at=now() WHERE id=%s",
                    (sha, attachment_id),
                )
                await enqueue_outbox(
                    conn,
                    caller.org_id,
                    STREAM_ATTACHMENT_REQUESTED,
                    {FIELD_ATTACHMENT_ID: str(attachment_id)},
                    caller.request_id,
                )
        return await self.get(caller, attachment_id)

    async def extract(
        self, attachment_id: UUID, *, org_id: str, request_id: str | None = None
    ) -> ExtractResult | None:
        # Hold the row lock through extraction: redelivery and deletion cannot race the final write.
        async with self._pool.connection() as conn, conn.transaction():
            row = await (
                await conn.execute(
                    (
                        b"SELECT a.*,o.external_parsing FROM chat_attachments a JOIN orgs o ON "
                        b"o.id=a.org_id WHERE a.org_id=%s AND a.id=%s AND a.deleted_at IS NULL AND "
                        b"a.expires_at>now() FOR UPDATE OF a"
                    ),
                    (org_id, attachment_id),
                )
            ).fetchone()
            if row is None or row["status"] != AttachmentStatus.PROCESSING:
                return None
            try:
                with tempfile.TemporaryDirectory(dir=self._config.work_dir) as directory:
                    path = Path(directory) / (str(attachment_id) + row["extension"])
                    if (
                        await self._storage.download_to(ATTACHMENT_BUCKET, self.key(row), path)
                        != row["sha256"]
                    ):
                        raise AppError(ErrorCode.ATTACHMENT_FAILED)  # noqa: TRY301
                    result = await extract_document(
                        self._parser,
                        path,
                        row["extension"],
                        external_parsing=row["external_parsing"],
                        chars_per_token=self._config.attachment_chars_per_token,
                        inline_max_tokens=self._config.attachment_inline_max_tokens,
                        span_attributes={
                            "request_id": request_id or new_job_id(),
                            "org_id": org_id,
                            "file_id": str(attachment_id),
                        },
                    )
                if result.mode == AttachmentMode.INDEXED and result.document is not None:
                    model_id, dims = await self._indexer.index(row, result.document)
                    await conn.execute(
                        b"UPDATE chat_attachments SET embedding_model_id=%s,embedding_dims=%s WHERE id=%s",
                        (model_id, dims, attachment_id),
                    )
                if result.markdown is not None:
                    await self._storage.put_bytes(
                        ATTACHMENT_BUCKET,
                        self.key(row) + MARKDOWN_SUFFIX,
                        result.markdown.encode(),
                        MARKDOWN_CONTENT_TYPE,
                    )
                await conn.execute(
                    (
                        b"UPDATE chat_attachments SET "
                        b"status='ready',mode=%s,page_count=%s,token_estimate=%s,"
                        b"error_code=NULL,updated_at=now() WHERE id=%s"
                    ),
                    (result.mode, result.page_count, result.token_estimate, attachment_id),
                )
                return result  # noqa: TRY300
            except AppError as exc:
                await conn.execute(
                    b"UPDATE chat_attachments SET status='failed',error_code=%s,updated_at=now() WHERE id=%s",
                    (exc.code.value, attachment_id),
                )
                return None

    async def content(self, caller: Caller, attachment_id: UUID) -> dict[str, Any]:
        row = await self.get(caller, attachment_id)
        self.require_ready(row)
        markdown = None
        if row["mode"] != AttachmentMode.IMAGE:
            try:
                stream = await self._storage.stream_object(ATTACHMENT_BUCKET, self.key(row) + MARKDOWN_SUFFIX)
            except AppError as exc:
                # Rows extracted before markdown was kept for every mode have no object; preview degrades.
                if exc.code != ErrorCode.KB_FILE_NOT_FOUND:
                    raise
            else:
                markdown = (b"".join([part async for part in stream])).decode()
        return {
            "mode": row["mode"],
            "markdown": markdown,
            "pageCount": row["page_count"],
            "tokenEstimate": row["token_estimate"],
        }

    @staticmethod
    def require_ready(row: dict[str, Any]) -> None:
        if row["status"] == AttachmentStatus.FAILED:
            raise AppError(ErrorCode.ATTACHMENT_FAILED)
        if row["status"] != AttachmentStatus.READY:
            raise AppError(ErrorCode.ATTACHMENT_NOT_READY)

    async def copy_to_kb(self, caller: Caller, attachment_id: UUID) -> KbFile:
        if caller.kb_id is None or caller.conversation_id is None:
            raise AppError(ErrorCode.FORBIDDEN)
        if self._file_service is None:
            raise AppError(ErrorCode.INTERNAL_ERROR)
        async with self._pool.connection() as conn, conn.transaction():
            row = await repository.get(conn, caller.org_id, caller.conversation_id, attachment_id, lock=True)
            if row is None:
                raise AppError(ErrorCode.ATTACHMENT_NOT_FOUND)
            self.require_ready(row)
            return await self._file_service.import_object(
                caller,
                UUID(caller.kb_id),
                row["name"],
                row["size_bytes"],
                row["sha256"],
                ATTACHMENT_BUCKET,
                self.key(row),
            )

    async def delete(self, caller: Caller, attachment_id: UUID) -> None:
        row = await self.get(caller, attachment_id)
        await self.remove_row(row)

    async def remove_row(self, row: dict[str, Any]) -> None:
        async with self._pool.connection() as conn, conn.transaction():
            locked = await (
                await conn.execute(
                    b"SELECT * FROM chat_attachments WHERE org_id=%s AND id=%s FOR UPDATE",
                    (row["org_id"], row["id"]),
                )
            ).fetchone()
            if locked is None:
                return
            row = locked
            await self._indexer.delete(row)
            await self._storage.remove(ATTACHMENT_BUCKET, self.key(row))
            await self._storage.remove(ATTACHMENT_BUCKET, self.key(row) + MARKDOWN_SUFFIX)
            await conn.execute(
                b"DELETE FROM chat_attachments WHERE org_id=%s AND id=%s", (row["org_id"], row["id"])
            )
