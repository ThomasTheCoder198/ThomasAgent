from dataclasses import dataclass
from math import ceil
from pathlib import Path
from typing import Final

from thomas_ragx.attachments.model import AttachmentMode
from thomas_ragx.parsing.model import ParsedDocument
from thomas_ragx.parsing.service import ParseService, SpanAttributes

IMAGE_EXTENSIONS: Final = frozenset({".png", ".jpg", ".jpeg"})
MARKDOWN_SEPARATOR: Final = "\n\n"


@dataclass(frozen=True)
class ExtractResult:
    mode: AttachmentMode
    markdown: str | None
    page_count: int | None
    token_estimate: int | None
    document: ParsedDocument | None = None


def render_markdown(document: ParsedDocument) -> str:
    parts: list[str] = []
    previous: tuple[str, object] | None = None
    for block in document.blocks:
        locator = block.locator
        marker = (
            ("sheet", locator.sheet)
            if locator.sheet is not None
            else ("trang", locator.page)
            if locator.page is not None
            else None
        )
        if marker is not None and marker != previous:
            parts.append(f"[{marker[0]} {marker[1]}]")
        previous = marker
        parts.append(block.text)
    rendered = MARKDOWN_SEPARATOR.join(parts)
    return (
        MARKDOWN_SEPARATOR + rendered
        if document.blocks
        and (document.blocks[0].locator.page is not None or document.blocks[0].locator.sheet is not None)
        else rendered
    )


async def extract_document(
    parser: ParseService,
    path: Path,
    extension: str,
    *,
    external_parsing: bool,
    chars_per_token: int,
    inline_max_tokens: int,
    span_attributes: SpanAttributes | None = None,
) -> ExtractResult:
    if extension in IMAGE_EXTENSIONS:
        return ExtractResult(AttachmentMode.IMAGE, None, None, None)
    document = await parser.parse(
        path, extension, external_parsing=external_parsing, span_attributes=span_attributes
    )
    markdown = render_markdown(document)
    estimate = ceil(len(markdown) / chars_per_token)
    return ExtractResult(
        AttachmentMode.INLINE if estimate <= inline_max_tokens else AttachmentMode.INDEXED,
        markdown,
        document.page_count,
        estimate,
        document,
    )
