from thomas_ragx.eval.golden import Expected, GoldenItem
from thomas_ragx.eval.report import ItemOutcome
from thomas_ragx.eval.slices import by_slice, slice_ids


def _item(item_id, category="A2", lang="vi", fmt="pdf", subtype=None, style="clean"):
    expected = (Expected("a.pdf", "q"),) if category == "A2" else ()
    return GoldenItem(item_id, lang, category, "q?", expected, subtype=subtype, style=style, format=fmt)


def _outcome(item_id, category="A2", lang="vi", score=1.0):
    scores = {"recall@5": score} if category == "A2" else {"noEvidenceRate": score}
    return ItemOutcome(item_id, category, lang, 1 if score else None, (), 10.0, False, scores)


ITEMS = [
    _item("g-1", subtype="table"),
    _item("g-2", subtype="figure", style="user"),
    _item("g-3", fmt="docx", lang="en"),
    _item("g-4", category="A5", fmt=None),
]


def test_by_slice_keys_cover_category_lang_format_subtype_and_style():
    outcomes = [
        _outcome("g-1"),
        _outcome("g-2", score=0.0),
        _outcome("g-3", lang="en"),
        _outcome("g-4", "A5"),
    ]
    sliced = by_slice(outcomes, ITEMS)
    assert {
        "category:A2",
        "category:A5",
        "lang:vi",
        "lang:en",
        "format:pdf",
        "format:docx",
        "subtype:table",
        "subtype:figure",
        "style:user",
        "style:clean",
    } == set(sliced)
    assert sliced["subtype:figure"]["recall@5"] == {"value": 0.0, "n": 1}
    assert sliced["format:pdf"]["recall@5"] == {"value": 0.5, "n": 2}
    assert sliced["category:A5"] == {"noEvidenceRate": {"value": 1.0, "n": 1}}


def test_a_slice_without_a_scored_item_is_absent():
    only_unscored = [ItemOutcome("g-1", "A2", "vi", None, (), 1.0, False, {})]
    assert by_slice(only_unscored, [_item("g-1", subtype="table")]) == {}


def test_slice_ids_hold_every_set_item_with_the_attribute_sorted_and_skip_missing_attributes():
    ids = slice_ids(ITEMS)
    assert (
        ids["format:pdf"] == ["g-1", "g-2"]
        and ids["subtype:table"] == ["g-1"]
        and ids["style:user"] == ["g-2"]
    )
    assert "format:None" not in ids and not any(k.startswith("subtype:None") for k in ids)
    assert ids["category:A5"] == ["g-4"]
