import json
from pathlib import Path
from typing import Any

import httpx
import pytest
from typer.testing import CliRunner

from thomas_ragx import cli
from thomas_ragx.eval.compare import RETRIEVAL_METRICS

IDS = [f"g-{i:03d}" for i in range(30)]


def _report(*, cost: float = 0.02, ones: int = 30, p95: float = 200.0) -> dict[str, Any]:
    metrics = {}
    for name in sorted(RETRIEVAL_METRICS):
        scores = [1.0] * (ones if name == "recall@5" else len(IDS)) + [0.0] * (
            len(IDS) - (ones if name == "recall@5" else len(IDS))
        )
        metrics[name] = {
            "value": sum(scores) / len(scores),
            "n": len(IDS),
            "perItem": [{"id": i, "score": s} for i, s in zip(IDS, scores, strict=True)],
        }
    return {
        "schema": "m6-report/1",
        "kind": "retrieval",
        "setSha256": "a" * 64,
        "metrics": metrics,
        "cost": {"perRunUsd": cost, "unpricedCalls": 0},
        "latencyMs": {"p50": 1.0, "p95": p95},
        "slices": {},
        "sliceIds": {"format:pdf": IDS[:20]},
    }


@pytest.fixture(autouse=True)
def _config_env(monkeypatch: pytest.MonkeyPatch) -> Any:
    # Config validation wants the MinIO secrets even though compare and publish never touch MinIO.
    monkeypatch.setenv("RAG_MINIO_ACCESS_KEY", "a")
    monkeypatch.setenv("RAG_MINIO_SECRET_KEY", "s")
    # configure_logging is process-global; other tests capture logs with structlog's own config.
    monkeypatch.setattr(cli, "configure_logging", lambda *_: None)
    cli.load_config.cache_clear()
    yield
    cli.load_config.cache_clear()


def _write(path: Path, report: dict[str, Any]) -> str:
    path.write_text(json.dumps(report), encoding="utf-8")
    return str(path)


def _compare(tmp_path: Path, before: dict[str, Any], after: dict[str, Any], *extra: str) -> Any:
    args = [
        "eval",
        "compare",
        "--before",
        _write(tmp_path / "a.json", before),
        "--after",
        _write(tmp_path / "b.json", after),
    ]
    return CliRunner().invoke(cli.app, [*args, *extra])


def test_compare_exits_zero_with_an_improvement_and_writes_the_gate_file(tmp_path: Path) -> None:
    out = tmp_path / "gate.json"
    result = _compare(tmp_path, _report(), _report(cost=0.016), "--gate", "--out", str(out))
    assert result.exit_code == 0, result.output
    gate = json.loads(out.read_text(encoding="utf-8"))
    assert gate["accepted"] is True and gate["reasons"] and "skippedSlices" in gate


def test_compare_exits_one_without_an_improvement_and_one_for_a_violation(tmp_path: Path) -> None:
    assert _compare(tmp_path, _report(), _report()).exit_code == 1
    assert _compare(tmp_path, _report(), _report(p95=300.0, cost=0.01)).exit_code == 1


def test_compare_guard_accepts_a_clean_report_and_improve_names_the_win(tmp_path: Path) -> None:
    assert _compare(tmp_path, _report(), _report(), "--guard").exit_code == 0
    assert _compare(tmp_path, _report(), _report(cost=0.016), "--improve", "cost.perRunUsd").exit_code == 0
    assert _compare(tmp_path, _report(), _report(cost=0.016), "--improve", "latencyMs.p95").exit_code == 1


def test_compare_prints_a_gate_error_and_exits_three(tmp_path: Path) -> None:
    broken = _report()
    del broken["metrics"]["mrr"]
    result = _compare(tmp_path, _report(), broken)
    assert result.exit_code == 3
    assert "mrr" in json.loads(result.output.strip().splitlines()[-1])["error"]


def test_compare_min_slice_items_defaults_to_config_and_can_be_overridden(tmp_path: Path) -> None:
    out = tmp_path / "gate.json"
    _compare(tmp_path, _report(), _report(cost=0.016), "--out", str(out))
    assert (
        json.loads(out.read_text(encoding="utf-8"))["skippedSlices"] == []
    )  # 20 items >= the config default of 10
    _compare(tmp_path, _report(), _report(cost=0.016), "--min-slice-items", "25", "--out", str(out))
    skipped = json.loads(out.read_text(encoding="utf-8"))["skippedSlices"]
    assert {"slice": "format:pdf", "metric": "mrr", "n": 20, "minSliceItems": 25} in skipped


def test_publish_sends_a_metadata_only_experiment_for_the_report(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    seen: list[str] = []

    async def fake_publish(
        report: Any, items: Any, *, phoenix_url: str, client: httpx.AsyncClient, include_content: bool
    ) -> str:
        seen.append(f"{phoenix_url}|{include_content}|{len(items)}|{client.base_url}")
        return "exp-1"

    monkeypatch.setattr(cli, "publish_report", fake_publish)
    golden = tmp_path / "set.jsonl"
    golden.write_text(
        json.dumps({"id": "x", "lang": "en", "category": "A1", "question": "q", "expected": []}),
        encoding="utf-8",
    )
    report = _write(tmp_path / "r.json", _report())
    result = CliRunner().invoke(
        cli.app,
        ["eval", "publish", "--report", report, "--set", str(golden), "--phoenix-url", "http://p:6006"],
    )
    assert result.exit_code == 0, result.output
    assert seen == ["http://p:6006|False|1|http://p:6006"]
    result = CliRunner().invoke(
        cli.app,
        [
            "eval",
            "publish",
            "--report",
            report,
            "--set",
            str(golden),
            "--phoenix-url",
            "http://p:6006",
            "--include-content",
        ],
    )
    assert seen[-1].startswith("http://p:6006|True|")


def test_gate_mode_still_prints_the_reasons_violations_and_skipped_slices(tmp_path: Path) -> None:
    result = _compare(tmp_path, _report(), _report(cost=0.016), "--gate", "--min-slice-items", "25")
    assert result.exit_code == 0, result.output
    verdict = json.loads(result.output.strip().splitlines()[-1])
    assert verdict["accepted"] is True and verdict["reasons"] and verdict["violations"] == []
    assert {"slice": "format:pdf", "metric": "mrr", "n": 20, "minSliceItems": 25} in verdict["skippedSlices"]
