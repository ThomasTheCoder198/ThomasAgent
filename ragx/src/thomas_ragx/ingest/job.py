from dataclasses import dataclass
from uuid import UUID

from thomas_ragx.db.outbox import PAYLOAD_FILE_ID, PAYLOAD_KB_ID, PAYLOAD_VERSION
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.worker.consumer import StreamMessage


@dataclass(frozen=True)
class IngestJob:
    org_id: str
    kb_id: UUID
    file_id: UUID
    version: int
    request_id: str

    @classmethod
    def from_message(cls, message: StreamMessage) -> "IngestJob":
        try:
            return cls(
                org_id=message.org_id,
                kb_id=UUID(str(message.payload[PAYLOAD_KB_ID])),
                file_id=UUID(str(message.payload[PAYLOAD_FILE_ID])),
                version=int(message.payload[PAYLOAD_VERSION]),
                request_id=message.request_id,
            )
        except (KeyError, ValueError, TypeError):
            raise AppError(ErrorCode.VALIDATION_FAILED) from None  # a malformed job never becomes valid
