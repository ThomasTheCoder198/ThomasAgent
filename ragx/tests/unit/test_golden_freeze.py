import json
from pathlib import Path
from typing import Any

import pytest
from typer.testing import CliRunner

from thomas_ragx import cli
from thomas_ragx.eval.freeze import FIGURE_ITEMS_MIN, TARGET_MIX, check_frozen, freeze, sample_table
from thomas_ragx.eval.golden import GoldenError, file_sha256, load_golden

NOW = "2026-10-30"


def _line(item_id: str, category: str, **extra: Any) -> dict[str, Any]:
    expected = [] if category in {"A1", "A4", "A5"} else [{"file": "a.pdf", "quote": "nghỉ phép", "page": 1}]
    base: dict[str, Any] = {
        "id": item_id,
        "lang": "vi",
        "category": category,
        "question": f"Câu | hỏi\n{item_id}?",
        "expected": expected,
        "expectedAnswer": "12 ngày",
        "verifierNote": "supported",
    }
    if category == "A3":
        base["history"] = [{"role": "user", "text": "Chào"}]
    return {**base, **extra}


def _files(tmp_path: Path, *, figure_items: int = 12, skip: str | None = None) -> tuple[Path, Path]:
    lines = [_line(f"{c}-{n}", c) for c in TARGET_MIX if c != skip for n in range(3)]
    for n in range(figure_items):
        lines.append(
            _line(f"fig-{n}", "A2", subtype="figure", expected=[{"file": "a.pdf", "quote": "", "page": 2}])
        )
    set_path = tmp_path / "set.jsonl"
    set_path.write_text("\n".join(json.dumps(x, ensure_ascii=False) for x in lines) + "\n", encoding="utf-8")
    manifest = tmp_path / "manifest.json"
    manifest.write_text('{"version": 1, "documents": []}\n', encoding="utf-8")
    return set_path, manifest


def test_target_mix_is_the_spec_mix_and_the_floor_equals_the_slice_minimum() -> None:
    assert sum(TARGET_MIX.values()) == pytest.approx(1.0)
    assert TARGET_MIX["A2"] == pytest.approx(0.45)
    assert FIGURE_ITEMS_MIN == 10


def test_freeze_refuses_a_set_with_fewer_than_the_minimum_figure_items(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path, figure_items=FIGURE_ITEMS_MIN - 3)
    with pytest.raises(GoldenError, match="figure"):
        freeze(set_path, manifest, tmp_path / "set.frozen.json", now=lambda: NOW, owner_reviewed=True)
    assert not (tmp_path / "set.frozen.json").exists()


def test_freeze_refuses_without_the_owner_review(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    with pytest.raises(GoldenError, match="owner"):
        freeze(set_path, manifest, tmp_path / "set.frozen.json", now=lambda: NOW, owner_reviewed=False)


def test_freeze_refuses_a_set_missing_a_target_category(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path, skip="A4")
    with pytest.raises(GoldenError, match="A4"):
        freeze(set_path, manifest, tmp_path / "set.frozen.json", now=lambda: NOW, owner_reviewed=True)


def test_freeze_refuses_a_set_with_a_loader_error(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    set_path.write_text(set_path.read_text(encoding="utf-8") + '{"id": "bad"}\n', encoding="utf-8")
    with pytest.raises(GoldenError, match="line"):
        freeze(set_path, manifest, tmp_path / "set.frozen.json", now=lambda: NOW, owner_reviewed=True)


def test_freeze_writes_hashes_counts_and_the_time(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    out = tmp_path / "set.frozen.json"
    freeze(set_path, manifest, out, now=lambda: NOW, owner_reviewed=True)
    record = json.loads(out.read_text(encoding="utf-8"))
    assert record == {
        "setSha256": file_sha256(set_path),
        "manifestSha256": file_sha256(manifest),
        "frozenAt": NOW,
        "items": 18 + 12,
        "byCategory": {"A1": 3, "A2": 15, "A3": 3, "A4": 3, "A5": 3, "A6": 3},
    }
    assert out.read_bytes().endswith(b"\n") and b"\r" not in out.read_bytes()


def test_freeze_then_check_detects_any_edit(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    frozen = tmp_path / "set.frozen.json"
    freeze(set_path, manifest, frozen, now=lambda: NOW, owner_reviewed=True)
    check_frozen(set_path, manifest, frozen)
    set_path.write_text(set_path.read_text(encoding="utf-8") + "\n", encoding="utf-8")
    with pytest.raises(GoldenError, match=r"set\.jsonl"):
        check_frozen(set_path, manifest, frozen)


def test_freeze_refuses_to_replace_the_single_existing_record(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    frozen = tmp_path / "set.frozen.json"
    freeze(set_path, manifest, frozen, now=lambda: NOW, owner_reviewed=True)
    original = frozen.read_bytes()
    with pytest.raises(GoldenError, match="already frozen"):
        freeze(set_path, manifest, frozen, now=lambda: "later", owner_reviewed=True)
    assert frozen.read_bytes() == original


def test_check_detects_a_changed_manifest_and_a_missing_or_broken_frozen_file(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    frozen = tmp_path / "set.frozen.json"
    with pytest.raises(GoldenError, match="not frozen"):
        check_frozen(set_path, manifest, frozen)
    freeze(set_path, manifest, frozen, now=lambda: NOW, owner_reviewed=True)
    manifest.write_text('{"version": 1, "documents": [] }\n', encoding="utf-8")
    with pytest.raises(GoldenError, match=r"manifest\.json"):
        check_frozen(set_path, manifest, frozen)
    frozen.write_text("{", encoding="utf-8")
    with pytest.raises(GoldenError, match=r"set\.frozen\.json"):
        check_frozen(set_path, manifest, frozen)


def test_sample_table_lists_the_owner_review_columns_and_escapes_cells(tmp_path: Path) -> None:
    set_path, _ = _files(tmp_path)
    items = load_golden(set_path)
    notes = {"A2-0": "supported"}
    table = sample_table([i for i in items if i.id in {"A2-0", "fig-0"}], notes)
    rows = table.splitlines()
    assert rows[0] == "| id | category | question | expected answer | quote | page | verifier note |"
    assert rows[1].startswith("| --- |")
    assert len(rows) == 4
    body = "\n".join(rows[2:])
    assert "Câu \\| hỏi A2-0?" in body and "supported" in body
    assert "| 2 |" in body  # the figure item's page


# --- CLI -------------------------------------------------------------------------------------------


@pytest.fixture(autouse=True)
def _env(monkeypatch: pytest.MonkeyPatch) -> Any:
    monkeypatch.setenv("RAG_MINIO_ACCESS_KEY", "a")
    monkeypatch.setenv("RAG_MINIO_SECRET_KEY", "s")
    cli.load_config.cache_clear()
    yield
    cli.load_config.cache_clear()


def _golden(*args: str) -> Any:
    return CliRunner().invoke(cli.app, ["eval", "golden", *args])


def _logged(output: str) -> list[dict[str, Any]]:
    return [json.loads(line) for line in output.splitlines() if line.startswith("{")]


def test_filter_drops_rejected_ids_from_the_candidate_and_records_them(tmp_path: Path) -> None:
    candidate, _ = _files(tmp_path)
    candidate = candidate.rename(tmp_path / "set.candidate.jsonl")
    dropped = tmp_path / "set.dropped.json"
    dropped.write_text(json.dumps({"g-9": "quote"}), encoding="utf-8")
    out = tmp_path / "set.jsonl"
    result = _golden(
        "filter",
        "--candidate",
        str(candidate),
        "--dropped",
        str(dropped),
        "--out",
        str(out),
        "--reject",
        "A1-0",
    )
    assert result.exit_code == 0, result.output
    assert "A1-0" not in {i.id for i in load_golden(out)} and len(load_golden(out)) == 29
    assert json.loads(dropped.read_text(encoding="utf-8")) == {"g-9": "quote", "A1-0": "owner"}


def test_filter_refuses_an_unknown_reject_id(tmp_path: Path) -> None:
    candidate, _ = _files(tmp_path)
    candidate = candidate.rename(tmp_path / "set.candidate.jsonl")
    result = _golden(
        "filter",
        "--candidate", str(candidate),
        "--dropped", str(tmp_path / "d.json"),
        "--out", str(tmp_path / "set.jsonl"),
        "--reject", "nope",
    )  # fmt: skip
    assert result.exit_code == 1 and not (tmp_path / "set.jsonl").exists()


def test_sample_writes_a_markdown_table_that_includes_figure_items(tmp_path: Path) -> None:
    set_path, _ = _files(tmp_path)
    out = tmp_path / "sample.md"
    result = _golden("sample", "--set", str(set_path), "--n", "10", "--seed", "7", "--out", str(out))
    assert result.exit_code == 0, result.output
    text = out.read_text(encoding="utf-8")
    assert text.count("\n| ") >= 10 and text.count("fig-") >= 2
    assert "\r" not in text


def test_the_freeze_command_needs_the_owner_flag_and_then_writes_the_file(tmp_path: Path) -> None:
    set_path, manifest = _files(tmp_path)
    frozen = tmp_path / "set.frozen.json"
    args = ["freeze", "--set", str(set_path), "--manifest", str(manifest), "--out", str(frozen)]
    refused = _golden(*args)
    assert refused.exit_code == 1 and not frozen.exists()
    assert any("owner" in str(line.get("problem", "")) for line in _logged(refused.output))
    done = _golden(*args, "--owner-reviewed")
    assert done.exit_code == 0, done.output
    check_frozen(set_path, manifest, frozen)


def test_eval_run_refuses_an_unfrozen_set_unless_allowed(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    set_path, manifest = _files(tmp_path)
    reached: list[bool] = []

    async def fake_eval(*_args: Any, **_kwargs: Any) -> dict[str, Any]:
        reached.append(True)
        return {"counts": {"scored": 0}, "metrics": {"recall@5": {"value": 0}, "mrr": {"value": 0}}}

    monkeypatch.setattr(cli, "_eval", fake_eval)
    base = [
        "eval",
        "run",
        "--set",
        str(set_path),
        "--org",
        "o",
        "--kb",
        "00000000-0000-0000-0000-000000000001",
    ]
    refused = CliRunner().invoke(cli.app, base)
    assert refused.exit_code == 1 and reached == []
    freeze(set_path, manifest, tmp_path / "set.frozen.json", now=lambda: NOW, owner_reviewed=True)
    assert CliRunner().invoke(cli.app, base).exit_code == 0 and reached == [True]
    set_path.write_text(set_path.read_text(encoding="utf-8") + "\n", encoding="utf-8")
    assert CliRunner().invoke(cli.app, base).exit_code == 1
    assert CliRunner().invoke(cli.app, [*base, "--allow-unfrozen"]).exit_code == 0 and reached == [True, True]
