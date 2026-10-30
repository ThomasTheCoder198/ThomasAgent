import pytest

from thomas_ragx.eval.compare import E2E_METRICS, RETRIEVAL_METRICS, GateError, compare, parse_improve

N = 500
SET_LEVEL = {"routerFastPrecision"}


def _ids(n=N):
    return [f"g-{i:04d}" for i in range(n)]


def _metric(ids, scores):
    return {
        "value": sum(scores) / len(scores),
        "n": len(scores),
        "perItem": [{"id": i, "score": s} for i, s in zip(ids, scores, strict=True)],
    }


def _report(
    *,
    kind="retrieval",
    ids=None,
    ones=None,
    cost=0.02,
    unpriced=0,
    p95=200.0,
    slices=None,
    slice_ids=None,
    measures=None,
):
    """`ones` maps a metric name to how many leading items score 1.0; every other required metric is all ones.
    `slice_ids` maps a slice name to its id list; `measures` maps a measure name to (value, unit)."""
    ids = ids if ids is not None else _ids()
    ones = ones or {}
    names = RETRIEVAL_METRICS if kind == "retrieval" else E2E_METRICS
    metrics = {}
    for name in sorted(names):
        if name in SET_LEVEL:
            metrics[name] = {"value": 1.0, "n": 14, "setLevel": True}
            continue
        k = ones.get(name, len(ids))
        metrics[name] = _metric(ids, [1.0] * k + [0.0] * (len(ids) - k))
    return {
        "schema": "m6-report/1",
        "kind": kind,
        "setSha256": "a" * 64,
        "metrics": metrics,
        "cost": {"perRunUsd": cost, "unpricedCalls": unpriced},
        "latencyMs": {"p50": 100.0, "p95": p95},
        "slices": slices or {},
        "sliceIds": slice_ids or {},
        "measures": {
            name: {"value": v, "unit": unit, "n": 100, "ids": ["d" * 64], "unpriced": 0}
            for name, (v, unit) in (measures or {}).items()
        },
    }


def _run(before, after, **kw):
    return compare(before, after, samples=200, seed=1, **kw)


@pytest.mark.parametrize(
    "baseline_ones, exactly_minus_2pct, one_item_beyond", [(300, 294, 293), (450, 441, 440)]
)
def test_two_percent_is_relative_at_baselines_060_and_090(baseline_ones, exactly_minus_2pct, one_item_beyond):
    before = _report(ones={"recall@5": baseline_ones})
    at_limit = _run(before, _report(ones={"recall@5": exactly_minus_2pct}))
    assert at_limit.violations == [] and at_limit.status["recall@5"] == "ok"
    beyond = _run(before, _report(ones={"recall@5": one_item_beyond}))
    assert (
        beyond.status["recall@5"] == "dropped"
        and "recall@5" in beyond.violations[0]
        and beyond.exit_code == 1
    )


def test_a_two_point_absolute_drop_at_060_is_rejected():
    # 0.60 -> 0.58 is -0.02 absolute (the old rule passed it) but -3.3 % relative.
    result = _run(_report(ones={"recall@5": 300}), _report(ones={"recall@5": 290}))
    assert result.status["recall@5"] == "dropped" and not result.accepted


def test_identical_reports_accept_nothing_and_do_not_divide_by_zero():
    r = _report(ones={"recall@5": 300}, cost=0.0)
    result = _run(r, r)
    assert not result.accepted and result.reasons == [] and result.violations == [] and result.exit_code == 1


def test_small_drop_plus_a_cost_win_is_accepted():
    before = _report(ones={"recall@5": 450})
    after = _report(ones={"recall@5": 445}, cost=0.016)
    result = _run(before, after)
    assert result.accepted and any("cost" in reason for reason in result.reasons) and result.exit_code == 0


def test_cost_or_p95_worse_than_ten_percent_is_a_violation():
    result = _run(_report(), _report(p95=230.0))
    assert not result.accepted and any("p95" in v for v in result.violations)


def test_tiny_samples_are_inconclusive():
    result = _run(_report(ids=_ids(1)), _report(ids=_ids(1)))
    assert result.exit_code == 2 and result.status["mrr"] == "inconclusive"


@pytest.mark.parametrize("missing", ["locatorAccuracy", "recall@8", "noEvidenceRate"])
def test_a_missing_required_metric_is_a_gate_error_in_either_report(missing):
    broken = _report()
    del broken["metrics"][missing]
    with pytest.raises(GateError, match=missing):
        _run(_report(), broken)
    with pytest.raises(GateError, match=missing):
        _run(broken, _report())


def test_an_e2e_report_needs_the_judge_metrics():
    broken = _report(kind="e2e")
    del broken["metrics"]["faithfulness"]
    with pytest.raises(GateError, match="faithfulness"):
        _run(_report(kind="e2e"), broken)


@pytest.mark.parametrize("cost, unpriced", [(None, 0), (0.02, 2)])
def test_a_missing_or_unpriced_cost_is_a_gate_error(cost, unpriced):
    with pytest.raises(GateError, match="cost"):
        _run(_report(), _report(cost=cost, unpriced=unpriced))


def test_reordered_ids_of_equal_length_are_paired_by_id_not_by_position():
    before = _report(ones={"recall@5": 450})
    after = _report(ones={"recall@5": 450})
    for metric in after["metrics"].values():
        if "perItem" in metric:
            metric["perItem"].reverse()  # same scores per id, listed in the opposite order
    result = _run(before, after)
    assert result.metrics["recall@5"]["delta"] == 0 and result.metrics["recall@5"]["ci"] == [0.0, 0.0]
    # positional pairing would compare id g-0000 with g-0499 and report a non-zero interval


# --- dropped ids (6.1-9 item 3, ruling R-8p) ----------------------------------------------------------------
# B2: a provider failure dropped a different id in each e2e run and the old gate refused every such pair.
def test_one_dropped_id_is_compared_on_the_common_ids_and_listed():
    after = _report(ids=[*_ids(N - 1), "g-9999"])
    result = _run(_report(), after)
    assert result.dropped_ids == ["g-0499", "g-9999"]
    assert result.metrics["recall@5"]["n"] == N - 1
    assert result.to_json()["droppedIds"] == ["g-0499", "g-9999"]
    assert result.violations == []


def test_dropped_share_over_the_limit_refuses_with_a_gate_error():
    after = _report(ids=[*_ids(N - 11), *[f"x-{i}" for i in range(11)]])  # 22 of 511 ids = 4.3 %
    with pytest.raises(GateError, match="eval_max_dropped_share"):
        _run(_report(), after)
    assert _run(_report(), after, max_dropped_share=0.05).dropped_ids  # the limit is the typed config value


def test_the_dropped_share_is_taken_over_the_union_of_scored_ids():
    after = _report(ids=[*_ids(N - 5), *[f"x-{i}" for i in range(5)]])  # 10 of 505 = 1.98 %, under 2 %
    assert len(_run(_report(), after).dropped_ids) == 10


def test_an_id_skipped_by_both_e2e_reports_is_listed_and_counted_as_dropped():
    # R-8q skips a degraded item; skipped in both runs it is in neither perItem, and must not vanish silently.
    before, after = _report(kind="e2e", ids=_ids(N - 1)), _report(kind="e2e", ids=_ids(N - 1))
    before["skipped"] = after["skipped"] = ["g-0499"]
    result = _run(before, after)
    assert result.dropped_ids == ["g-0499"]
    assert result.dropped_share == pytest.approx(1 / N)
    after["skipped"] = ["g-0499", *_ids(N - 1)[:10]]
    after["metrics"] = _report(kind="e2e", ids=_ids(N - 1)[10:])["metrics"]
    with pytest.raises(GateError, match="eval_max_dropped_share"):
        _run(before, after)  # 11 of 500 = 2.2 %


def test_an_id_applicable_to_one_metric_of_one_report_only_is_still_a_gate_error():
    # Scored by both reports (not dropped) but missing from one metric of one: the set-derived applicability
    # changed, which a silent intersection would hide.
    after = _report()
    after["metrics"]["recall@5"]["perItem"].pop()
    with pytest.raises(GateError, match="recall@5"):
        _run(_report(), after)


def test_reports_with_no_common_scored_id_are_a_gate_error():
    with pytest.raises(GateError):
        _run(_report(ids=["a-1"]), _report(ids=["b-1"]), max_dropped_share=1.0)


def test_a3_skipped_retrieval_is_compared_on_its_own_ids_and_never_against_e2e():
    everything = _ids()
    a3 = set(everything[:75])
    retrieval_ids = [i for i in everything if i not in a3]
    retrieval = _run(_report(ids=retrieval_ids), _report(ids=retrieval_ids))
    e2e = _run(_report(kind="e2e", ids=everything), _report(kind="e2e", ids=everything))
    assert retrieval.metrics["recall@5"]["n"] == 425 and e2e.metrics["recall@5"]["n"] == 500
    with pytest.raises(GateError, match="kind"):
        _run(_report(ids=retrieval_ids), _report(kind="e2e", ids=everything))


def test_reports_of_different_frozen_sets_are_a_gate_error():
    other = _report()
    other["setSha256"] = "b" * 64
    with pytest.raises(GateError, match="setSha256"):
        _run(_report(), other)


def test_zero_drop_rejects_a_loss_the_two_percent_rule_allows():
    before = _report(ones={"locatorAccuracy": 450})
    after = _report(ones={"locatorAccuracy": 448})
    assert _run(before, after).violations == []
    strict = _run(before, after, zero_drop=("locatorAccuracy",))
    assert any("locatorAccuracy" in v for v in strict.violations) and strict.exit_code == 1


def test_zero_drop_on_a_slice_needs_the_slice_in_both_reports():
    table = {"subtype:table": {"locatorAccuracy": {"value": 0.9, "n": 40}}}
    before, after = _report(slices=table), _report(slices={})
    with pytest.raises(GateError, match="subtype:table"):
        _run(before, after, zero_drop=("locatorAccuracy@subtype:table",))


# --- measure metrics and --improve (coordinator ruling C8, index R19) ---------------------------------------
PARSE = ("parseCostUsdPerPage", "usd/page")
INGEST = ("ingestSecondsPerPage", "s/page")
STORAGE = ("vectorStorageBytesPerChunk", "bytes/chunk")


def _with(name_unit, value):
    return {name_unit[0]: (value, name_unit[1])}


@pytest.mark.parametrize(
    "kind, before_value, gain, small_gain",
    [(PARSE, 0.0100, 0.0089, 0.0095), (INGEST, 2.0, 1.7, 1.9), (STORAGE, 12288.0, 6144.0, 11800.0)],
)
def test_a_measure_metric_improves_at_minus_ten_percent_relative_and_only_when_named(
    kind, before_value, gain, small_gain
):
    name = kind[0]
    before = _report(measures=_with(kind, before_value))
    named = _run(before, _report(measures=_with(kind, gain)), improve=(name,))
    assert named.accepted and named.exit_code == 0 and any(name in reason for reason in named.reasons)
    assert not _run(
        before, _report(measures=_with(kind, gain))
    ).accepted  # unnamed: no improvement the default rule knows
    assert not _run(
        before, _report(measures=_with(kind, small_gain)), improve=(name,)
    ).accepted  # -5 % or -4 % is not enough


def test_exactly_minus_ten_percent_counts_as_the_improvement():
    result = _run(
        _report(measures=_with(PARSE, 0.0100)),
        _report(measures=_with(PARSE, 0.0090)),
        improve=("parseCostUsdPerPage",),
    )
    assert result.accepted  # GATE_TOLERANCE absorbs the float error of 0.009 / 0.01 - 1


def test_a_quality_improvement_is_plus_one_point_absolute_globally_or_on_a_named_slice():
    figure = _ids()[300:320]  # 20 ids, all 0 in the 300-ones baseline
    sliced = {"subtype:figure": figure}
    before = _report(ones={"recall@5": 300}, slice_ids=sliced)
    assert _run(
        before, _report(ones={"recall@5": 305}, slice_ids=sliced), improve=("recall@5",)
    ).accepted  # +0.010
    assert not _run(
        before, _report(ones={"recall@5": 304}, slice_ids=sliced), improve=("recall@5",)
    ).accepted  # +0.008
    after = _report(
        ones={"recall@5": 301}, slice_ids=sliced
    )  # one figure item recovered: slice +0.05, global +0.002
    assert _run(before, after, improve=("recall@5@subtype:figure",)).accepted
    assert not _run(before, after, improve=("recall@5",)).accepted


def test_guard_mode_accepts_a_clean_report_without_an_improvement_and_still_rejects_a_violation():
    clean = _run(_report(), _report(), guard=True)
    assert (
        clean.accepted and clean.exit_code == 0 and clean.reasons == []
    )  # no improvement needed in guard mode
    assert not _run(_report(), _report(p95=230.0), guard=True).accepted  # a +15 % p95 is still a violation
    assert not _run(_report(ones={"recall@5": 300}), _report(ones={"recall@5": 290}), guard=True).accepted
    with pytest.raises(GateError, match="guard"):
        _run(_report(), _report(), guard=True, improve=("cost.perRunUsd",))


def test_improve_names_split_the_slice_at_the_last_at_sign_followed_by_a_kind_prefix():
    assert parse_improve("recall@5") == ("recall@5", None)
    assert parse_improve("recall@5@subtype:figure") == ("recall@5", "subtype:figure")
    assert parse_improve("cost.perRunUsd") == ("cost.perRunUsd", None)
    assert parse_improve("parseCostUsdPerPage") == ("parseCostUsdPerPage", None)


def test_named_improvements_are_ored_and_an_unnamed_gain_does_not_count():
    before = _report(measures=_with(PARSE, 0.0100))
    after = _report(cost=0.016, measures=_with(PARSE, 0.0100))  # cost/run -20 %
    assert not _run(before, after, improve=("parseCostUsdPerPage",)).accepted
    assert _run(before, after, improve=("parseCostUsdPerPage", "cost.perRunUsd")).accepted


def test_an_unpriced_measure_is_checked_only_when_the_gate_names_it():
    # B2: the degraded file has no Datalab cents, so parseCostUsdPerPage has unpriced 1 in both baselines.
    before, after = _report(measures=_with(PARSE, 0.0100)), _report(measures=_with(PARSE, 0.0100))
    for report in (before, after):
        report["measures"]["parseCostUsdPerPage"]["unpriced"] = 1
    after["cost"]["perRunUsd"] = 0.016
    assert _run(before, after, improve=("cost.perRunUsd",)).accepted
    assert _run(before, after).accepted
    with pytest.raises(GateError, match="unpriced"):
        _run(before, after, improve=("parseCostUsdPerPage",))


def test_a_measure_metric_that_worsens_more_than_ten_percent_is_a_violation_even_when_unnamed():
    result = _run(_report(measures=_with(STORAGE, 12288.0)), _report(measures=_with(STORAGE, 14000.0)))
    assert any("vectorStorageBytesPerChunk" in v for v in result.violations) and result.exit_code == 1


def test_measure_metrics_must_be_paired_with_equal_unit_ids_and_a_priced_value():
    base = _report(measures=_with(PARSE, 0.0100))
    gain = _report(measures=_with(PARSE, 0.0089))
    wrong_unit = _report(measures={"parseCostUsdPerPage": (0.0089, "usd/doc")})
    with pytest.raises(GateError, match="unit"):
        _run(base, wrong_unit, improve=("parseCostUsdPerPage",))
    other_docs = _report(measures=_with(PARSE, 0.0089))
    other_docs["measures"]["parseCostUsdPerPage"]["ids"] = ["e" * 64]
    with pytest.raises(GateError, match="ids"):
        _run(base, other_docs, improve=("parseCostUsdPerPage",))
    unpriced = _report(measures=_with(PARSE, 0.0089))
    unpriced["measures"]["parseCostUsdPerPage"]["unpriced"] = 2
    with pytest.raises(GateError, match="unpriced"):
        _run(base, unpriced, improve=("parseCostUsdPerPage",))
    null_value = _report(measures=_with(PARSE, 0.0089))
    null_value["measures"]["parseCostUsdPerPage"]["value"] = None
    with pytest.raises(GateError, match="parseCostUsdPerPage"):
        _run(base, null_value, improve=("parseCostUsdPerPage",))
    with pytest.raises(GateError, match="parseCostUsdPerPage"):  # present in one report only
        _run(base, _report())
    with pytest.raises(GateError, match="ingestSecondsPerPage"):  # named but in neither report
        _run(base, gain, improve=("ingestSecondsPerPage",))
    with pytest.raises(GateError, match="nonsense"):
        _run(base, gain, improve=("nonsense",))


# --- generic required-slice gate (coordinator ruling C9, index R20) ---------------------------------------
def test_a_slice_only_regression_fails_although_the_whole_set_holds():
    table = _ids()[-20:]  # ids 480..499
    sliced = {"subtype:table": table}
    before = _report(ones={"recall@5": 500}, slice_ids=sliced)
    after = _report(
        ones={"recall@5": 490}, cost=0.016, slice_ids=sliced
    )  # whole set 0.98 (exactly -2 %), the slice 0.50, cost -20 %
    result = _run(before, after)
    assert result.status["recall@5"] == "ok"  # the whole-set rule alone would accept
    assert result.exit_code == 1 and not result.accepted
    assert any("recall@5@subtype:table" in v for v in result.violations)
    assert (
        result.slices["recall@5@subtype:table"]["status"] == "dropped"
        and result.slices["recall@5@subtype:table"]["n"] == 20
    )


def test_a_slice_below_the_minimum_size_is_skipped_and_reported_not_gated():
    tiny = _ids()[-9:]  # 9 < eval.min_slice_items (10)
    before = _report(ones={"recall@5": 500}, slice_ids={"subtype:table": tiny})
    after = _report(
        ones={"recall@5": 491}, cost=0.016, slice_ids={"subtype:table": tiny}
    )  # the 9 tiny-slice items all fail
    result = _run(before, after)
    assert result.violations == [] and result.accepted
    assert {
        "slice": "subtype:table",
        "metric": "recall@5",
        "n": 9,
        "minSliceItems": 10,
    } in result.skipped_slices
    strict = _run(before, after, min_slice_items=5)  # the minimum is a parameter, not a literal
    assert any("recall@5@subtype:table" in v for v in strict.violations) and strict.skipped_slices == []


def test_slice_size_counts_only_the_ids_the_metric_applies_to():
    everything = _ids()
    retrieval_ids = everything[75:]  # A3 items (first 75) are skipped in retrieval
    mixed = everything[70:82]  # 12 ids, 5 of them A3: 7 applicable < 10
    report = _report(ids=retrieval_ids, slice_ids={"category:A3": mixed})
    result = _run(report, report)
    assert {
        "slice": "category:A3",
        "metric": "recall@5",
        "n": 7,
        "minSliceItems": 10,
    } in result.skipped_slices


def test_mixed_applicability_reports_the_skipped_metric_even_when_recall_is_gated():
    pdf = _ids()[-12:]
    before = _report(kind="e2e", slice_ids={"format:pdf": pdf})
    after = _report(kind="e2e", slice_ids={"format:pdf": pdf}, cost=0.016)
    for report in (before, after):
        per_item = report["metrics"]["answerCorrectness"]["perItem"]
        report["metrics"]["answerCorrectness"] = _metric(
            [item["id"] for item in per_item if item["id"] not in pdf[:5]],
            [item["score"] for item in per_item if item["id"] not in pdf[:5]],
        )
    result = _run(before, after)
    assert result.slices["recall@5@format:pdf"]["n"] == 12
    assert {
        "slice": "format:pdf",
        "metric": "answerCorrectness",
        "n": 7,
        "minSliceItems": 10,
    } in result.skipped_slices
    assert not any(
        entry["slice"] == "format:pdf" and entry["metric"] == "recall@5" for entry in result.skipped_slices
    )


def test_slice_id_lists_that_differ_between_reports_are_a_gate_error():
    before = _report(slice_ids={"format:pdf": _ids()[:30]})
    after = _report(slice_ids={"format:pdf": _ids()[1:31]})
    with pytest.raises(GateError, match="sliceIds"):
        _run(before, after)


def test_style_slices_are_reported_but_never_gated():
    sliced = {"style:user": _ids()[-20:]}
    before = _report(ones={"recall@5": 500}, slice_ids=sliced)
    after = _report(ones={"recall@5": 490}, cost=0.016, slice_ids=sliced)
    assert _run(before, after).accepted


def test_a_metric_with_no_scored_item_is_a_gate_error_naming_the_metric():
    empty = _report()
    empty["metrics"]["mrr"] = {"value": None, "n": 0, "runs": [], "perItem": []}
    with pytest.raises(GateError, match="mrr"):
        _run(_report(), empty)
    with pytest.raises(GateError, match="mrr"):
        _run(empty, _report())


def test_missing_matching_frozen_set_hash_is_a_gate_error():
    before, after = _report(), _report()
    before.pop("setSha256")
    after.pop("setSha256")
    with pytest.raises(GateError, match="setSha256"):
        _run(before, after)


def test_nonfinite_per_item_score_is_a_gate_error():
    before, after = _report(), _report()
    after["metrics"]["mrr"]["perItem"][0]["score"] = float("nan")
    with pytest.raises(GateError, match="mrr"):
        _run(before, after)


def test_nonfinite_set_level_score_is_a_gate_error():
    before, after = _report(kind="e2e"), _report(kind="e2e")
    after["metrics"]["routerFastPrecision"]["value"] = float("nan")
    with pytest.raises(GateError, match="routerFastPrecision"):
        _run(before, after)


def test_zero_drop_slice_uses_paired_scores_not_summary_values():
    ids = _ids()[-20:]
    before = _report(slice_ids={"subtype:table": ids}, slices={"subtype:table": {"recall@5": {"value": 0.0}}})
    after = _report(
        ones={"recall@5": 480},
        slice_ids={"subtype:table": ids},
        slices={"subtype:table": {"recall@5": {"value": 0.0}}},
    )
    result = _run(before, after, zero_drop=("recall@5@subtype:table",))
    assert any(
        "recall@5@subtype:table" in violation and "zero-drop" in violation for violation in result.violations
    )
