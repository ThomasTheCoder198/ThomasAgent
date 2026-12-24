import uuid
from collections.abc import Mapping
from typing import Final
from uuid import UUID

from psycopg.types.json import Jsonb

from thomas_ragx.db.pool import Connection

STREAM_INGEST_REQUESTED: Final = "thomas.ingest.requested"
STREAM_KB_PURGE_REQUESTED: Final = "thomas.kb.purge.requested"
STREAM_ATTACHMENT_REQUESTED: Final = "thomas.attachment.requested"
KNOWN_STREAMS: Final = (STREAM_INGEST_REQUESTED, STREAM_KB_PURGE_REQUESTED, STREAM_ATTACHMENT_REQUESTED)
PURGE_KIND_KB: Final = "kb"
PURGE_KIND_FILE: Final = "file"
PURGE_KIND_ORG: Final = "org"
PAYLOAD_KIND: Final = "kind"
PAYLOAD_KB_ID: Final = "kb_id"
PAYLOAD_FILE_ID: Final = "file_id"
PAYLOAD_VERSION: Final = "version"


def ingest_payload(kb_id: UUID, file_id: UUID, version: int) -> dict[str, object]:
    return {PAYLOAD_KB_ID: str(kb_id), PAYLOAD_FILE_ID: str(file_id), PAYLOAD_VERSION: version}


def file_purge_payload(kb_id: UUID, file_id: UUID) -> dict[str, object]:
    return {PAYLOAD_KIND: PURGE_KIND_FILE, PAYLOAD_KB_ID: str(kb_id), PAYLOAD_FILE_ID: str(file_id)}


async def enqueue_outbox(
    conn: Connection, org_id: str, stream: str, payload: Mapping[str, object], request_id: str
) -> UUID:
    """Call inside the business transaction so the job exists exactly when the change does."""
    outbox_id = uuid.uuid4()
    await conn.execute(
        b"INSERT INTO outbox (id, org_id, stream, payload, request_id) VALUES (%s, %s, %s, %s, %s)",
        (outbox_id, org_id, stream, Jsonb(dict(payload)), request_id),
    )
    return outbox_id
