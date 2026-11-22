from enum import StrEnum
from typing import Final

FIELD_ATTACHMENT_ID: Final = "attachment_id"
MARKDOWN_CONTENT_TYPE: Final = "text/markdown"


class AttachmentStatus(StrEnum):
    UPLOADING = "uploading"
    PROCESSING = "processing"
    READY = "ready"
    FAILED = "failed"


class AttachmentMode(StrEnum):
    INLINE = "inline"
    INDEXED = "indexed"
    IMAGE = "image"
