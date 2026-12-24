from dataclasses import dataclass
from math import ceil
from pathlib import Path
from typing import Final

from thomas_ragx.attachments.model import AttachmentMode
from thomas_ragx.parsing.model import Block, ParsedDocument
from thomas_ragx.parsing.registry import IMAGE_EXTENSIONS
from thomas_ragx.parsing.service import ParseService, SpanAttributes

MARKDOWN_SEPARATOR: Final = "\n\n"
# Markers the model reads in the rendered text, in the product's default language.
SHEET_MARKER: Final = "sheet"
PAGE_MARKER: Final = "trang"


@dataclass(frozen=True)
class ExtractResult:
    mode: AttachmentMode
    markdown: str | None
    page_count: int | None
    token_estimate: int | None
    document: ParsedDocument | None = None


def _marker(block: Block) -> tuple[str, object] | None:
    if block.locator.sheet is not None:
        return SHEET_MARKER, block.locator.sheet
    if block.locator.page is not None:
        return PAGE_MARKER, block.locator.page
    return None


def render_markdown(document: ParsedDocument) -> str:
    parts: list[str] = []
    previous: tuple[str, object] | None = None
    for block in document.blocks:
        marker = _marker(block)
        if marker is not None and marker != previous:
            parts.append(f"[{marker[0]} {marker[1]}]")
        previous = marker
        parts.append(block.text)
    rendered = MARKDOWN_SEPARATOR.join(parts)
    # A document that opens with a marker starts with a blank line.
    return MARKDOWN_SEPARATOR + rendered if document.blocks and _marker(document.blocks[0]) else rendered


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
