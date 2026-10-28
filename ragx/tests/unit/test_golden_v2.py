import hashlib
from pathlib import Path

import pytest

from thomas_ragx.eval.golden import GoldenError, file_sha256, load_golden

SYNTHETIC = Path(__file__).parent.parent / "eval" / "synthetic.jsonl"


def _write(tmp_path: Path, *lines: str) -> Path:
    path = tmp_path / "set.jsonl"
    path.write_text("\n".join(lines) + "\n", encoding="utf-8", newline="\n")
    return path


def test_v1_synthetic_set_still_loads_with_defaults():
    items = load_golden(SYNTHETIC)
    assert len(items) == 34
    assert all(item.style == "clean" and item.history == () for item in items)


def test_v2_fields_round_trip(tmp_path):
    path = _write(
        tmp_path,
        '{"id":"g1","lang":"vi","category":"A3","subtype":"clause","style":"user","format":"pdf",'
        '"question":"con trong thu viec thi sao","history":[{"role":"user","text":"nghi phep"},'
        '{"role":"assistant","text":"12 ngay"}],"expectedAnswer":"x",'
        '"expected":[{"file":"a.pdf","page":2,"quote":"thu viec"}]}',
    )
    (item,) = load_golden(path)
    assert item.history[1].role == "assistant" and item.expected[0].page == 2
    assert item.expected_answer == "x" and item.format == "pdf"


@pytest.mark.parametrize(
    "line,needle",
    [
        (
            '{"id":"a","lang":"vi","category":"A2","question":"q","history":[{"role":"user","text":"t"}],"expected":[]}',
            "history",
        ),
        (
            '{"id":"a","lang":"vi","category":"A5","question":"q","expected":[{"file":"f","quote":"q"}]}',
            "expected",
        ),
        ('{"id":"a","lang":"vi","category":"A3","style":"user","question":"q","expected":[]}', "history"),
        ('{"id":"a","lang":"vi","category":"A2","style":"loud","question":"q","expected":[]}', "style"),
        (
            '{"id":"a","lang":"vi","category":"A2","question":"q","expected":[{"file":"f","page":0,"quote":"q"}]}',
            "page",
        ),
    ],
)
def test_invalid_lines_name_the_line(tmp_path, line, needle):
    with pytest.raises(GoldenError, match=rf"line 1.*{needle}"):
        load_golden(_write(tmp_path, line))


def test_duplicate_ids_are_rejected(tmp_path):
    row = '{"id":"a","lang":"vi","category":"A1","question":"xin chao","expected":[]}'
    with pytest.raises(GoldenError, match="duplicate id"):
        load_golden(_write(tmp_path, row, row))


def test_legacy_a3_without_v2_keys_still_loads(tmp_path):
    row = '{"id":"a","lang":"vi","category":"A3","question":"follow up","expected":[]}'
    (item,) = load_golden(_write(tmp_path, row))
    assert item.history == ()


def test_a3_page_key_requires_history(tmp_path):
    row = (
        '{"id":"a","lang":"vi","category":"A3","question":"follow up",'
        '"expected":[{"file":"f","quote":"q","page":2}]}'
    )
    with pytest.raises(GoldenError, match=r"line 1.*history"):
        load_golden(_write(tmp_path, row))


def test_empty_history_key_on_non_a3_is_rejected(tmp_path):
    row = '{"id":"a","lang":"vi","category":"A1","question":"hello","expected":[],"history":[]}'
    with pytest.raises(GoldenError, match=r"line 1.*history"):
        load_golden(_write(tmp_path, row))


@pytest.mark.parametrize(
    "row,needle",
    [
        ('{"id":"a",', "JSON"),
        ("[]", "object"),
        ('{"id":"a","lang":"vi","category":"A1","question":"hello"}', "expected"),
        ('{"id":"a","lang":"vi","category":"A3","history":"hello","question":"q","expected":[]}', "history"),
        (
            '{"id":"a","lang":"vi","category":"A2","question":"q",'
            '"expected":[{"file":"f","quote":"q","page":true}]}',
            "page",
        ),
        (
            '{"id":"a","lang":"vi","category":"A2","question":"q","expected":[{"file":"f","quote":1}]}',
            "quote",
        ),
    ],
)
def test_malformed_rows_have_line_numbered_schema_errors(tmp_path, row, needle):
    with pytest.raises(GoldenError, match=rf"line 1.*{needle}"):
        load_golden(_write(tmp_path, row))


def test_a_figure_item_may_cite_a_page_without_a_quote(tmp_path):
    (item,) = load_golden(
        _write(
            tmp_path,
            '{"id":"f1","lang":"vi","category":"A2","subtype":"figure","format":"pdf",'
            '"question":"bieu do doanh thu quy 3",'
            '"expected":[{"file":"bao-cao.pdf","page":4,"quote":""}]}',
        )
    )
    assert item.subtype == "figure" and item.expected[0].quote == "" and item.expected[0].page == 4


@pytest.mark.parametrize(
    "line",
    [
        # a quote-less entry on a non-figure item
        '{"id":"a","lang":"vi","category":"A2","subtype":"table","question":"q","expected":[{"file":"f","page":1,"quote":""}]}',
        # a quote-less figure entry with no page: nothing to match against
        '{"id":"a","lang":"vi","category":"A2","subtype":"figure","question":"q","expected":[{"file":"f","quote":""}]}',
    ],
)
def test_quote_less_evidence_needs_a_figure_item_and_a_page(tmp_path, line):
    with pytest.raises(GoldenError, match=r"line 1.*quote"):
        load_golden(_write(tmp_path, line))


def test_file_sha256_matches_hashlib_over_several_chunks(tmp_path):
    path = tmp_path / "blob.bin"
    payload = b"golden" * 400_000
    path.write_bytes(payload)
    assert file_sha256(path) == hashlib.sha256(payload).hexdigest()
