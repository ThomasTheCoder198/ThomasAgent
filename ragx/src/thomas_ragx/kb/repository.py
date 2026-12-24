from typing import Final
from uuid import UUID

from psycopg.rows import DictRow

from thomas_ragx.db.pool import Connection
from thomas_ragx.kb.model import KnowledgeBase, Org, collection_name_for
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.registry.model import ModelRecord

KB_SELECT: Final = (
    b"SELECT kb.id, kb.org_id, kb.name, kb.is_default, kb.embedding_dims, kb.embedding_model_id, "
    b"kb.collection_name, kb.describe_images, kb.embedding_dimensions_requested, "
    b"kb.created_at, kb.updated_at, "
    b"m.name AS embedding_model, "
    b"(SELECT count(*) FROM kb_files f WHERE f.kb_id = kb.id AND f.deleted_at IS NULL "
    b"AND f.status <> 'uploading') AS file_count "
    b"FROM knowledge_bases kb JOIN models m ON m.id = kb.embedding_model_id "
    b"WHERE kb.deleted_at IS NULL AND kb.org_id = %s"
)


def to_kb(row: DictRow) -> KnowledgeBase:
    return KnowledgeBase(
        id=row["id"],
        org_id=row["org_id"],
        name=row["name"],
        is_default=row["is_default"],
        embedding_model=row["embedding_model"],
        embedding_model_id=row["embedding_model_id"],
        embedding_dims=row["embedding_dims"],
        collection_name=row["collection_name"],
        file_count=row["file_count"],
        describe_images=row["describe_images"],
        embedding_dimensions_requested=row["embedding_dimensions_requested"],
        created_at=row["created_at"],
        updated_at=row["updated_at"],
    )


async def upsert_org(
    conn: Connection, org_id: str, name: str, external_parsing: bool, settings_version: int
) -> None:
    if await org_deleted(conn, org_id):
        raise AppError(ErrorCode.ORG_DELETING)
    await conn.execute(
        b"INSERT INTO orgs (id, name, external_parsing, settings_version) VALUES (%s, %s, %s, %s) "
        b"ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, "
        b"external_parsing = EXCLUDED.external_parsing, settings_version = EXCLUDED.settings_version, "
        b"updated_at = now() WHERE orgs.settings_version < EXCLUDED.settings_version AND NOT orgs.deleting",
        (org_id, name, external_parsing, settings_version),
    )


async def serialize_org_changes(conn: Connection, org_id: str) -> None:
    """Held until the transaction ends, so provisioning and deletion of one org never interleave."""
    await conn.execute(b"SELECT pg_advisory_xact_lock(hashtextextended(%s, 0))", (org_id,))


async def tombstone_org(conn: Connection, org_id: str) -> None:
    """Records the deletion, marks the org and hides its KBs; the worker purges the data afterwards."""
    await conn.execute(b"INSERT INTO deleted_orgs (id) VALUES (%s) ON CONFLICT DO NOTHING", (org_id,))
    await conn.execute(b"UPDATE orgs SET deleting = true WHERE id = %s", (org_id,))
    # Wait for any publication holding a KB lock before suppressing subsequent ingest claims.
    await conn.execute(
        b"UPDATE knowledge_bases SET deleted_at = COALESCE(deleted_at, now()) WHERE org_id = %s",
        (org_id,),
    )


async def any_kb_id(conn: Connection, org_id: str) -> UUID | None:
    """The next KB of the org, tombstoned ones included; None once the purge has removed them all."""
    row = await (
        await conn.execute(b"SELECT id FROM knowledge_bases WHERE org_id = %s ORDER BY id LIMIT 1", (org_id,))
    ).fetchone()
    return row["id"] if row else None


async def delete_org_jobs(conn: Connection, org_id: str) -> None:
    await conn.execute(b"DELETE FROM idempotency_keys WHERE org_id = %s", (org_id,))
    await conn.execute(b"DELETE FROM outbox WHERE org_id = %s", (org_id,))


async def delete_org_row(conn: Connection, org_id: str) -> None:
    await conn.execute(b"DELETE FROM orgs WHERE id = %s", (org_id,))


async def lock_org(conn: Connection, org_id: str) -> DictRow | None:
    return await (await conn.execute(b"SELECT * FROM orgs WHERE id = %s FOR UPDATE", (org_id,))).fetchone()


async def org_exists(conn: Connection, org_id: str) -> bool:
    return (
        await (
            await conn.execute(b"SELECT 1 FROM orgs WHERE id = %s AND NOT deleting FOR SHARE", (org_id,))
        ).fetchone()
        is not None
    )


async def org_deleted(conn: Connection, org_id: str) -> bool:
    return (
        await (await conn.execute(b"SELECT 1 FROM deleted_orgs WHERE id = %s", (org_id,))).fetchone()
        is not None
    )


async def default_kb_id(conn: Connection, org_id: str) -> UUID | None:
    row = await (
        await conn.execute(b"SELECT id FROM knowledge_bases WHERE org_id = %s AND is_default", (org_id,))
    ).fetchone()
    return row["id"] if row else None


async def insert_kb(
    conn: Connection,
    kb_id: UUID,
    org_id: str,
    name: str,
    is_default: bool,
    model: ModelRecord,
    *,
    describe_images: bool = False,
    dims_override: int | None = None,
) -> None:
    if model.embedding_dims is None:
        # The registry measures dims before assigning the role, so this is a legacy or corrupt row.
        raise AppError(ErrorCode.LLM_MODEL_CAPABILITY_MISMATCH)
    dims = dims_override or model.embedding_dims
    # One collection per (model, size): a reduced KB never shares vectors with the native one.
    collection = collection_name_for(model.id, dims)
    await conn.execute(
        b"INSERT INTO knowledge_bases "
        b"(id, org_id, name, is_default, embedding_model_id, embedding_dims, "
        b"collection_name, describe_images, embedding_dimensions_requested) "
        b"VALUES (%s, %s, %s, %s, %s, %s, %s, %s, %s)",
        (kb_id, org_id, name, is_default, model.id, dims, collection, describe_images, dims_override),
    )


async def get_kb(conn: Connection, org_id: str, kb_id: UUID) -> KnowledgeBase | None:
    row = await (await conn.execute(KB_SELECT + b" AND kb.id = %s", (org_id, kb_id))).fetchone()
    return to_kb(row) if row else None


async def lock_kb(conn: Connection, org_id: str, kb_id: UUID) -> KnowledgeBase | None:
    row = await (
        await conn.execute(KB_SELECT + b" AND kb.id = %s FOR UPDATE OF kb", (org_id, kb_id))
    ).fetchone()
    return to_kb(row) if row else None


# Default KB first, then name; keyset (is_default DESC, name, id) so a cursor never skips equal names.
KB_ORDER: Final = b" ORDER BY kb.is_default DESC, kb.name, kb.id LIMIT %s"
KB_AFTER: Final = b" AND (kb.is_default < %s OR (kb.is_default = %s AND (kb.name, kb.id) > (%s, %s)))"


async def list_kbs(
    conn: Connection, org_id: str, after: tuple[bool, str, UUID] | None, limit: int
) -> list[KnowledgeBase]:
    if after is None:
        cursor = await conn.execute(KB_SELECT + KB_ORDER, (org_id, limit))
    else:
        is_default, name, kb_id = after
        cursor = await conn.execute(
            KB_SELECT + KB_AFTER + KB_ORDER, (org_id, is_default, is_default, name, kb_id, limit)
        )
    return [to_kb(row) for row in await cursor.fetchall()]


async def rename_kb(conn: Connection, org_id: str, kb_id: UUID, name: str) -> bool:
    cursor = await conn.execute(
        b"UPDATE knowledge_bases SET name = %s, updated_at = now() "
        b"WHERE id = %s AND org_id = %s AND deleted_at IS NULL",
        (name, kb_id, org_id),
    )
    return cursor.rowcount > 0


async def mark_kb_deleted(conn: Connection, org_id: str, kb_id: UUID) -> None:
    await conn.execute(
        b"UPDATE knowledge_bases SET deleted_at = now(), updated_at = now() WHERE id = %s AND org_id = %s",
        (kb_id, org_id),
    )


def to_org(row: DictRow, default_kb: UUID) -> Org:
    return Org(
        id=row["id"],
        name=row["name"],
        external_parsing=row["external_parsing"],
        settings_version=row["settings_version"],
        default_kb_id=default_kb,
        created_at=row["created_at"],
    )


async def lock_collection(conn: Connection, org_id: str, kb_id: UUID) -> str | None:
    """Include tombstones so publication and purge hold the same lock until external writes finish."""
    row = await (
        await conn.execute(
            b"SELECT collection_name FROM knowledge_bases WHERE id = %s AND org_id = %s FOR UPDATE",
            (kb_id, org_id),
        )
    ).fetchone()
    return row["collection_name"] if row is not None else None


async def delete_kb_row(conn: Connection, org_id: str, kb_id: UUID) -> None:
    await conn.execute(
        b"DELETE FROM knowledge_bases WHERE id = %s AND org_id = %s AND deleted_at IS NOT NULL",
        (kb_id, org_id),
    )
