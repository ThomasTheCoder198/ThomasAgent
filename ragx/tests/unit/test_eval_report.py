import json
from pathlib import Path

import pytest

from thomas_ragx.eval.golden import load_golden, normalize
from thomas_ragx.eval.report import percentile


def test_percentile_is_nearest_rank() -> None:
    values = [10.0, 20.0, 30.0, 40.0, 50.0, 60.0, 70.0, 80.0, 90.0, 100.0]
    assert (percentile(values, 0.5), percentile(values, 0.95)) == (50.0, 100.0)
    assert percentile([7.0], 0.95) == 7.0


def test_normalize_is_nfc_lowercase_and_collapses_spaces() -> None:
    # "Hợp đồng" typed with combining marks; ơ needs the horn (U+031B) as well as the dot below.
    decomposed = "Hợp  đồng"
    assert normalize(decomposed) == "hợp đồng"


def test_load_golden_reads_jsonl_and_skips_blank_lines(tmp_path: Path) -> None:
    item = {
        "id": "x-1",
        "lang": "en",
        "category": "A2",
        "question": "q?",
        "expected": [{"file": "a.md", "quote": "text"}],
    }
    path = tmp_path / "set.jsonl"
    path.write_text(json.dumps(item) + "\n\n", encoding="utf-8")
    (loaded,) = load_golden(path)
    assert (loaded.id, loaded.category, loaded.expected[0].file) == ("x-1", "A2", "a.md")


def test_load_golden_rejects_an_unknown_category(tmp_path: Path) -> None:
    path = tmp_path / "set.jsonl"
    path.write_text(
        json.dumps({"id": "x", "lang": "en", "category": "Z9", "question": "q", "expected": []}),
        encoding="utf-8",
    )
    with pytest.raises(ValueError, match="line 1"):
        load_golden(path)


def _report():
    from thomas_ragx.eval.report import EvalReport, IngestThroughput, ItemOutcome

    outcomes = [
        ItemOutcome(
            "g-1",
            "A2",
            "vi",
            1,
            (True,),
            10.0,
            False,
            {"recall@5": 1.0, "recall@8": 1.0, "mrr": 1.0, "locatorAccuracy": 1.0},
        ),
        ItemOutcome(
            "g-2",
            "A2",
            "vi",
            None,
            (),
            30.0,
            False,
            {"recall@5": 0.0, "recall@8": 0.0, "mrr": 0.0, "locatorAccuracy": 0.0},
        ),
        ItemOutcome("g-3", "A5", "vi", None, (), 20.0, True, {"noEvidenceRate": 1.0}),
    ]
    return EvalReport(
        items=4,
        scored=2,
        recall={5: 0.5, 8: 0.5},
        mrr=0.5,
        locator_accuracy=1.0,
        no_evidence_rate=1.0,
        unresolved=[],
        latency_ms_p50=20.0,
        latency_ms_p95=30.0,
        ingest=IngestThroughput(1, 2, 3.0, 4.0),
        outcomes=outcomes,
        skipped_follow_up=1,
        cost={"perRunUsd": 0.01, "unpricedCalls": 0, "priced": {"provider": 3, "price": 0}},
        slices={"category:A2": {"recall@5": {"value": 0.5, "n": 2}}},
        slice_ids={"category:A2": ["g-1", "g-2"]},
    )


def test_the_report_is_the_m6_envelope_with_per_item_scores_and_the_old_keys_under_legacy() -> None:
    data = _report().to_json(label="m6-test", set_sha256="a" * 64)
    assert (data["schema"], data["kind"], data["label"], data["setSha256"]) == (
        "m6-report/1",
        "retrieval",
        "m6-test",
        "a" * 64,
    )
    assert data["costSource"] == "provider-calls"
    assert data["counts"] == {"items": 4, "scored": 3, "skippedFollowUp": 1}
    recall = data["metrics"]["recall@5"]
    assert recall["value"] == 0.5 and recall["n"] == 2 and recall["runs"] == [0.5]
    assert recall["perItem"] == [{"id": "g-1", "score": 1.0}, {"id": "g-2", "score": 0.0}]
    assert data["metrics"]["noEvidenceRate"]["perItem"] == [{"id": "g-3", "score": 1.0}]
    assert data["latencyMs"] == {"p50": 20.0, "p95": 30.0}
    assert data["cost"]["perRunUsd"] == 0.01 and data["slices"] and data["sliceIds"]
    assert "measures" not in data
    assert data["legacy"]["recall"] == {"5": 0.5, "8": 0.5} and data["legacy"]["outcomes"][0]["id"] == "g-1"


def test_a_metric_nobody_is_scored_on_has_no_value_and_no_items() -> None:
    from dataclasses import replace

    data = replace(_report(), outcomes=[]).to_json()
    assert data["metrics"]["mrr"] == {"value": None, "n": 0, "runs": [], "perItem": []}


def test_measures_are_added_only_when_the_run_asked_for_them() -> None:
    from dataclasses import replace

    data = replace(_report(), measures={"parseCostUsdPerPage": {"value": 1}}).to_json()
    assert data["measures"] == {"parseCostUsdPerPage": {"value": 1}}
