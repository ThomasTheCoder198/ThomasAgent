from collections.abc import Sequence
from dataclasses import dataclass
from enum import StrEnum
from pathlib import Path

import pymupdf


class PdfRoute(StrEnum):
    LOCAL = "local"
    DATALAB = "datalab"


@dataclass(frozen=True)
class PageStat:
    chars: int
    tables: int


def page_stats(path: Path) -> list[PageStat]:
    try:
        # Opening bytes avoids retaining a Windows filename handle after a corrupt-PDF exception.
        document = pymupdf.open(stream=path.read_bytes(), filetype="pdf")  # type: ignore[no-untyped-call]
    except Exception:
        raise ValueError("unreadable PDF") from None
    with document:
        if document.needs_pass:
            raise ValueError("encrypted PDF")
        return [
            PageStat(
                len(page.get_text("text").strip()),  # type: ignore[no-untyped-call]  # PyMuPDF partial types
                len(page.find_tables().tables),  # type: ignore[no-untyped-call]
            )
            for page in document.pages()
        ]


def decide(
    stats: Sequence[PageStat],
    *,
    min_chars_per_page: int,
    min_text_page_ratio: float,
    tables_to_datalab: bool,
) -> PdfRoute:
    if not stats or (tables_to_datalab and any(page.tables for page in stats)):
        return PdfRoute.DATALAB
    text_pages = sum(page.chars >= min_chars_per_page for page in stats)
    if text_pages / len(stats) < min_text_page_ratio:
        return PdfRoute.DATALAB
    return PdfRoute.LOCAL


def route_pdf(
    path: Path,
    *,
    min_chars_per_page: int,
    min_text_page_ratio: float,
    tables_to_datalab: bool,
) -> PdfRoute:
    try:
        return decide(
            page_stats(path),
            min_chars_per_page=min_chars_per_page,
            min_text_page_ratio=min_text_page_ratio,
            tables_to_datalab=tables_to_datalab,
        )
    except Exception:
        # Failed inspection must preserve the established Datalab-first parse policy.
        return PdfRoute.DATALAB
