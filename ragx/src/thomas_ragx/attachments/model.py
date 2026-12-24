from enum import StrEnum
from typing import Final

FIELD_ATTACHMENT_ID: Final = "attachment_id"
MARKDOWN_CONTENT_TYPE: Final = "text/markdown"


class AttachmentStatus(StrEnum):
    UPLOADING = "uploading"
    PROCESSING = "processing"
    READY = "ready"
    FAILED = "failed"


# A message for a `failed` row can only be a dead-letter replay, which runs the extraction again.
EXTRACTABLE_STATUSES: Final = (AttachmentStatus.PROCESSING, AttachmentStatus.FAILED)


class AttachmentMode(StrEnum):
    INLINE = "inline"
    INDEXED = "indexed"
    IMAGE = "image"
