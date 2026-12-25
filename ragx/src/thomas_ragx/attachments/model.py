from enum import StrEnum
from typing import Final

FIELD_ATTACHMENT_ID: Final = "attachment_id"
MARKDOWN_CONTENT_TYPE: Final = "text/markdown"


class AttachmentStatus(StrEnum):
    UPLOADING = "uploading"
    PROCESSING = "processing"
    READY = "ready"
    FAILED = "failed"


# A `failed` row is claimable like a failed KB file: a dead-letter replay (or a redelivered message) runs the
# extraction again.
EXTRACTABLE_STATUSES: Final = (AttachmentStatus.PROCESSING, AttachmentStatus.FAILED)


class AttachmentMode(StrEnum):
    INLINE = "inline"
    INDEXED = "indexed"
    IMAGE = "image"
