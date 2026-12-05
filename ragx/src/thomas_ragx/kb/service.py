import uuid
from collections.abc import AsyncIterator
from contextlib import asynccontextmanager, nullcontext
from typing import Final, Protocol
from uuid import UUID

from psycopg import errors as pg_errors

from thomas_ragx.auth.caller import Caller
from thomas_ragx.db.outbox import PURGE_KIND_KB, PURGE_KIND_ORG, STREAM_KB_PURGE_REQUESTED, enqueue_outbox
from thomas_ragx.db.pool import Pool
from thomas_ragx.kb import repository
from thomas_ragx.kb.model import DEFAULT_KB_NAME, KnowledgeBase, Org
from thomas_ragx.kb.repository import Connection
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.pagination import (
    CODE_INVALID,
    FIELD_CURSOR,
    decode_cursor,
    encode_cursor,
    field_error,
    page_params,
    split_page,
)
from thomas_ragx.providers.usage_scope import FLOW_PROBE, UsageLedger
from thomas_ragx.registry.model import ModelRecord, ProviderAccess, Role
from thomas_ragx.registry.service import LLMProviderService

KB_CURSOR_PARTS: Final = 3
FLAG_SET: Final = "1"
FLAG_CLEAR: Final = "0"


def encode_kb_cursor(kb: KnowledgeBase) -> str:
    return encode_cursor([FLAG_SET if kb.is_default else FLAG_CLEAR, kb.name, str(kb.id)])


def decode_kb_cursor(value: str) -> tuple[bool, str, UUID]:
    flag, name, kb_id = decode_cursor(value, KB_CURSOR_PARTS)
    try:
        return flag == FLAG_SET, name, UUID(kb_id)
    except ValueError:
        raise field_error(FIELD_CURSOR, CODE_INVALID) from None


async def require_org(conn: Connection, org_id: str) -> None:
    if await repository.org_deleted(conn, org_id):
        raise AppError(ErrorCode.NOT_FOUND)
    if not await repository.org_exists(conn, org_id):
        raise AppError(ErrorCode.ORG_NOT_PROVISIONED)


class DimensionProbe(Protocol):
    async def probe_embedding_dimensions(
        self, access: ProviderAccess, model: ModelRecord, dimensions: int
    ) -> int: ...


class KnowledgeBaseService:
    def __init__(
        self,
        pool: Pool,
        registry: LLMProviderService,
        *,
        probe: DimensionProbe,
        dims_override_enabled: bool,
        page_default_limit: int,
        page_max_limit: int,
        usage: UsageLedger | None = None,
    ) -> None:
        self._usage = usage
        self._pool = pool
        self._registry = registry
        self._probe = probe
        self._dims_override_enabled = dims_override_enabled
        self._page_default = page_default_limit
        self._page_max = page_max_limit

    async def _checked_dims_override(self, requested: int | None) -> tuple[int | None, UUID | None]:
        """The reduced size to store (None: native) and the model it was probed on. The provider is called
        before the transaction, like every probe, and a model that cannot return that size is refused."""
        if requested is None or not self._dims_override_enabled:
            return None, None
        handle = await self._registry.role_handle(Role.EMBEDDING)
        native = handle.record.embedding_dims
        if native is None:
            raise AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)
        if requested > native:
            raise AppError(
                ErrorCode.VALIDATION_FAILED,
                details={"fields": [{"field": "embeddingDimensions", "code": "TOO_LARGE"}]},
            )
        if requested == native:
            return None, None
        returned = await self._probe.probe_embedding_dimensions(handle.access, handle.record, requested)
        if returned != requested:
            raise AppError(
                ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH
            )  # the vectors would not fit the collection
        return requested, handle.record.id

    @asynccontextmanager
    async def _transaction(self) -> AsyncIterator[Connection]:
        async with self._pool.connection() as conn, conn.transaction():
            yield conn

    async def provision(
        self, caller: Caller, org_id: str, name: str, external_parsing: bool, settings_version: int
    ) -> Org:
        if org_id != caller.org_id:
            raise AppError(ErrorCode.FORBIDDEN)
        async with self._transaction() as conn:
            await conn.execute(b"SELECT pg_advisory_xact_lock(hashtextextended(%s, 0))", (caller.org_id,))
            await repository.upsert_org(conn, org_id, name, external_parsing, settings_version)
            # The row lock serializes concurrent first provisions; the partial unique index is the backstop.
            org_row = await repository.lock_org(conn, org_id)
            if org_row is None:
                raise AppError(ErrorCode.INTERNAL_ERROR)
            default_id = await repository.default_kb_id(conn, org_id)
            if default_id is None:
                model = await self._registry.role_model(conn, Role.EMBEDDING)
                default_id = uuid.uuid4()
                await repository.insert_kb(conn, default_id, org_id, DEFAULT_KB_NAME, True, model)
            return repository.to_org(org_row, default_id)

    async def list_page(
        self, caller: Caller, cursor: str | None, limit: int | None
    ) -> tuple[list[KnowledgeBase], str | None, int]:
        params = page_params(cursor, limit, default=self._page_default, maximum=self._page_max)
        after = decode_kb_cursor(params.cursor) if params.cursor else None
        async with self._pool.connection() as conn:
            await require_org(conn, caller.org_id)
            rows = await repository.list_kbs(conn, caller.org_id, after, params.fetch_limit)
        page, more = split_page(rows, params.limit)
        return page, (encode_kb_cursor(page[-1]) if more else None), params.limit

    async def delete_org(self, caller: Caller, org_id: str, request_id: str) -> None:
        if org_id != caller.org_id:
            raise AppError(ErrorCode.FORBIDDEN)
        async with self._transaction() as conn:
            await conn.execute(b"SELECT pg_advisory_xact_lock(hashtextextended(%s, 0))", (caller.org_id,))
            org = await repository.lock_org(conn, caller.org_id)
            if org is None:
                raise AppError(ErrorCode.NOT_FOUND)
            await conn.execute(
                b"INSERT INTO deleted_orgs (id) VALUES (%s) ON CONFLICT DO NOTHING", (caller.org_id,)
            )
            await conn.execute(b"UPDATE orgs SET deleting = true WHERE id = %s", (caller.org_id,))
            # Wait for any publication holding a KB lock before suppressing subsequent ingest claims.
            await conn.execute(
                b"UPDATE knowledge_bases SET deleted_at = COALESCE(deleted_at, now()) WHERE org_id = %s",
                (caller.org_id,),
            )
            await enqueue_outbox(
                conn, caller.org_id, STREAM_KB_PURGE_REQUESTED, {"kind": PURGE_KIND_ORG}, request_id
            )

    async def create(
        self,
        caller: Caller,
        name: str,
        *,
        describe_images: bool = False,
        embedding_dimensions: int | None = None,
    ) -> KnowledgeBase:
        kb_id = uuid.uuid4()
        # The size probe is a billed embedding call: attribute it to the signed org, not to the platform.
        probe_scope = (
            nullcontext()
            if self._usage is None
            else self._usage.scope(org_id=caller.org_id, flow=FLOW_PROBE, request_id=caller.request_id)
        )
        async with probe_scope:
            dims_override, probed_model_id = await self._checked_dims_override(embedding_dimensions)
        try:
            async with self._transaction() as conn:
                await require_org(conn, caller.org_id)
                model = await self._registry.role_model(conn, Role.EMBEDDING)
                if probed_model_id is not None and model.id != probed_model_id:
                    raise AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)  # the role moved during the probe
                await repository.insert_kb(
                    conn,
                    kb_id,
                    caller.org_id,
                    name,
                    False,
                    model,
                    describe_images=describe_images,
                    dims_override=dims_override,
                )
                created = await repository.get_kb(conn, caller.org_id, kb_id)
        except pg_errors.UniqueViolation:
            raise AppError(ErrorCode.CONFLICT) from None
        if created is None:
            raise AppError(ErrorCode.INTERNAL_ERROR)
        return created

    async def get(self, caller: Caller, kb_id: UUID) -> KnowledgeBase:
        async with self._pool.connection() as conn:
            await require_org(conn, caller.org_id)
            kb = await repository.get_kb(conn, caller.org_id, kb_id)
        if kb is None:
            raise AppError(ErrorCode.KB_NOT_FOUND)
        return kb

    async def rename(self, caller: Caller, kb_id: UUID, name: str) -> KnowledgeBase:
        try:
            async with self._transaction() as conn:
                await require_org(conn, caller.org_id)
                if not await repository.rename_kb(conn, caller.org_id, kb_id, name):
                    raise AppError(ErrorCode.KB_NOT_FOUND)
                renamed = await repository.get_kb(conn, caller.org_id, kb_id)
        except pg_errors.UniqueViolation:
            raise AppError(ErrorCode.CONFLICT) from None
        if renamed is None:
            raise AppError(ErrorCode.KB_NOT_FOUND)
        return renamed

    async def delete(self, caller: Caller, kb_id: UUID, request_id: str) -> None:
        async with self._transaction() as conn:
            await require_org(conn, caller.org_id)
            kb = await repository.lock_kb(conn, caller.org_id, kb_id)
            if kb is None:
                raise AppError(ErrorCode.KB_NOT_FOUND)
            if kb.is_default:
                raise AppError(ErrorCode.CONFLICT)
            await repository.mark_kb_deleted(conn, caller.org_id, kb_id)
            await enqueue_outbox(
                conn,
                caller.org_id,
                STREAM_KB_PURGE_REQUESTED,
                {"kind": PURGE_KIND_KB, "kb_id": str(kb_id)},
                request_id,
            )
