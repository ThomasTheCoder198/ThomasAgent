from datetime import timedelta
from uuid import UUID

from psycopg.rows import DictRow

from thomas_ragx.kb.repository import Connection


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
