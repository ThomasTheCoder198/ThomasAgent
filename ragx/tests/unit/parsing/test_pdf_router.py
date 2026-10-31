from pathlib import Path

import pymupdf
import pytest

from thomas_ragx.parsing.pdf_router import PageStat, PdfRoute, decide, page_stats, route_pdf

_P = dict(min_chars_per_page=500, min_text_page_ratio=0.9, tables_to_datalab=True)


def _text_pdf(tmp_path: Path, pages: int = 2, text: str = "?i?u 5. " * 80) -> Path:
    path = tmp_path / "text.pdf"
    with pymupdf.open() as doc:
        for _ in range(pages):
            page = doc.new_page()
            page.insert_textbox(pymupdf.Rect(40, 40, 550, 800), text, fontsize=11)
        doc.save(path)
    return path


def _one_page_pdf_without_text(tmp_path: Path) -> Path:
    path = tmp_path / "blank.pdf"
    with pymupdf.open() as doc:
        doc.new_page()
        doc.save(path)
    return path


def _encrypted_pdf(tmp_path: Path) -> Path:
    path = tmp_path / "encrypted.pdf"
    with pymupdf.open() as doc:
        doc.new_page().insert_text((40, 40), "Private text")
        doc.save(path, encryption=pymupdf.PDF_ENCRYPT_AES_256, owner_pw="owner", user_pw="reader")
    return path


def _corrupt_pdf(tmp_path: Path) -> Path:
    path = tmp_path / "broken.pdf"
    path.write_bytes(b"not a PDF")
    return path


def test_dense_text_pages_route_local():
    assert decide([PageStat(1800, 0)] * 10, **_P) is PdfRoute.LOCAL


def test_a_scan_with_no_text_layer_routes_datalab():
    assert decide([PageStat(0, 0)] * 8, **_P) is PdfRoute.DATALAB


def test_text_pages_below_the_page_ratio_route_datalab():
    assert decide([PageStat(1800, 0)] * 8 + [PageStat(10, 0)] * 2, **_P) is PdfRoute.DATALAB
    assert decide([PageStat(1800, 0)] * 9 + [PageStat(10, 0)], **_P) is PdfRoute.LOCAL


def test_any_table_routes_datalab_when_tables_go_to_datalab():
    stats = [PageStat(1800, 0)] * 9 + [PageStat(1800, 1)]
    assert decide(stats, **_P) is PdfRoute.DATALAB
    assert decide(stats, **{**_P, "tables_to_datalab": False}) is PdfRoute.LOCAL


def test_empty_stats_route_datalab():
    assert decide([], **_P) is PdfRoute.DATALAB


def test_page_stats_counts_the_text_layer_of_a_generated_pdf(tmp_path):
    stats = page_stats(_text_pdf(tmp_path))
    assert len(stats) == 2 and all(s.chars > 400 for s in stats)


@pytest.mark.parametrize("make", [_encrypted_pdf, _corrupt_pdf, _one_page_pdf_without_text])
def test_route_pdf_of_an_encrypted_corrupt_or_textless_file_is_datalab_not_a_crash(tmp_path, make):
    assert route_pdf(make(tmp_path), **_P) is PdfRoute.DATALAB


@pytest.mark.parametrize("make", [_encrypted_pdf, _corrupt_pdf])
def test_page_stats_rejects_unreadable_input(tmp_path, make):
    with pytest.raises(ValueError):
        page_stats(make(tmp_path))


def test_one_dense_page_routes_local_and_thin_ocr_routes_datalab(tmp_path):
    assert route_pdf(_text_pdf(tmp_path, pages=1), **_P) is PdfRoute.LOCAL
    assert route_pdf(_text_pdf(tmp_path, pages=1, text="Thin OCR layer"), **_P) is PdfRoute.DATALAB


def test_real_table_is_detected(tmp_path):
    path = _text_pdf(tmp_path, pages=1)
    with pymupdf.open(path) as doc:
        page = doc[0]
        for x in (40, 140, 240):
            page.draw_line((x, 400), (x, 500))
        for y in (400, 450, 500):
            page.draw_line((40, y), (240, y))
        for x in (50, 150):
            for y in (420, 470):
                page.insert_text((x, y), "Cell")
        data = doc.tobytes()
    path.write_bytes(data)
    assert page_stats(path)[0].tables == 1
    assert route_pdf(path, **_P) is PdfRoute.DATALAB
