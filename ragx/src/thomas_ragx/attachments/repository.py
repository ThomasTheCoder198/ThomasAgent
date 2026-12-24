from datetime import timedelta
from uuid import UUID

from psycopg.rows import DictRow

from thomas_ragx.db.pool import Connection


async def get(
    conn: Connection, org_id: str, conversation_id: str, attachment_id: UUID, *, lock: bool = False
) -> DictRow | None:
    query = (
        b"SELECT * FROM chat_attachments WHERE org_id=%s AND conversation_id=%s AND id=%s "
        b"AND deleted_at IS NULL AND expires_at>now()"
    )
    if lock:
        query += b" FOR UPDATE"
    return await (await conn.execute(query, (org_id, conversation_id, attachment_id))).fetchone()


async def insert(
    conn: Connection,
    org_id: str,
    conversation_id: str,
    attachment_id: UUID,
    name: str,
    extension: str,
    size: int,
    ttl: timedelta,
) -> None:
    await conn.execute(
        (
            b"INSERT INTO "
            b"chat_attachments(id,org_id,conversation_id,name,extension,size_bytes,status,expires_at) "
            b"VALUES (%s,%s,%s,%s,%s,%s,'uploading',now()+%s) ON CONFLICT(id) DO NOTHING"
        ),
        (attachment_id, org_id, conversation_id, name, extension, size, ttl),
    )


async def mark_processing(conn: Connection, attachment_id: UUID, sha256: str) -> None:
    await conn.execute(
        b"UPDATE chat_attachments SET status='processing',sha256=%s,updated_at=now() WHERE id=%s",
        (sha256, attachment_id),
    )


async def lock_for_extraction(conn: Connection, org_id: str, attachment_id: UUID) -> DictRow | None:
    """The live row with its org's parsing setting, locked until the caller's transaction ends."""
    return await (
        await conn.execute(
            (
                b"SELECT a.*,o.external_parsing FROM chat_attachments a JOIN orgs o ON "
                b"o.id=a.org_id WHERE a.org_id=%s AND a.id=%s AND a.deleted_at IS NULL AND "
                b"a.expires_at>now() FOR UPDATE OF a"
            ),
            (org_id, attachment_id),
        )
    ).fetchone()


async def pin_embedding(conn: Connection, attachment_id: UUID, model_id: UUID, dims: int) -> None:
    await conn.execute(
        b"UPDATE chat_attachments SET embedding_model_id=%s,embedding_dims=%s WHERE id=%s",
        (model_id, dims, attachment_id),
    )


async def mark_ready(
    conn: Connection, attachment_id: UUID, mode: str, page_count: int | None, token_estimate: int | None
) -> None:
    await conn.execute(
        (
            b"UPDATE chat_attachments SET "
            b"status='ready',mode=%s,page_count=%s,token_estimate=%s,"
            b"error_code=NULL,updated_at=now() WHERE id=%s"
        ),
        (mode, page_count, token_estimate, attachment_id),
    )


async def mark_failed(conn: Connection, attachment_id: UUID, error_code: str) -> None:
    await conn.execute(
        b"UPDATE chat_attachments SET status='failed',error_code=%s,updated_at=now() WHERE id=%s",
        (error_code, attachment_id),
    )


async def fail_extraction(conn: Connection, org_id: str, attachment_id: UUID, error_code: str) -> bool:
    """False when the row is gone, expired or already past extraction."""
    cursor = await conn.execute(
        (
            b"UPDATE chat_attachments SET status='failed',error_code=%s,updated_at=now() WHERE org_id=%s "
            b"AND id=%s AND status='processing' AND deleted_at IS NULL AND expires_at>now()"
        ),
        (error_code, org_id, attachment_id),
    )
    return cursor.rowcount == 1


async def lock_row(conn: Connection, org_id: str, attachment_id: UUID) -> DictRow | None:
    """Unlike `get`, finds a deleted or expired row too: removal has to reach those."""
    return await (
        await conn.execute(
            b"SELECT * FROM chat_attachments WHERE org_id=%s AND id=%s FOR UPDATE",
            (org_id, attachment_id),
        )
    ).fetchone()


async def delete_row(conn: Connection, org_id: str, attachment_id: UUID) -> None:
    await conn.execute(b"DELETE FROM chat_attachments WHERE org_id=%s AND id=%s", (org_id, attachment_id))


async def delete_org(conn: Connection, org_id: str) -> None:
    await conn.execute(b"DELETE FROM chat_attachments WHERE org_id = %s", (org_id,))


async def lock_expired(conn: Connection) -> list[DictRow]:
    """Skips rows another sweeper or an extraction already holds."""
    return await (
        await conn.execute(
            b"SELECT * FROM chat_attachments WHERE expires_at<=now() ORDER BY expires_at FOR "
            b"UPDATE SKIP LOCKED"
        )
    ).fetchall()


async def indexed_for_conversation(conn: Connection, org_id: str, conversation_id: str) -> list[DictRow]:
    return await (
        await conn.execute(
            b"SELECT id,embedding_model_id,embedding_dims FROM chat_attachments "
            b"WHERE org_id=%s AND conversation_id=%s AND status='ready' AND mode='indexed' "
            b"AND deleted_at IS NULL AND expires_at>now()",
            (org_id, conversation_id),
        )
    ).fetchall()
