from thomas_ragx.ingest.figure_filter import FigureInfo, should_describe

CFG = dict(min_side_px=150, min_area_ratio=0.02)


def test_tiny_icon_is_skipped():
    assert not should_describe(FigureInfo(40, 40, 0.001, "a"), set(), **CFG)


def test_thin_banner_is_skipped():
    assert not should_describe(FigureInfo(900, 60, 0.01, "b"), set(), **CFG)


def test_full_page_chart_is_described():
    assert should_describe(FigureInfo(1200, 800, 0.4, "c"), set(), **CFG)


def test_a_repeated_logo_is_described_at_most_once():
    seen: set[str] = set()
    logo = FigureInfo(300, 300, 0.05, "logo")
    assert should_describe(logo, seen, **CFG)
    assert not should_describe(logo, seen, **CFG)


def test_thresholds_are_inclusive_and_rejected_hashes_are_not_seen():
    seen: set[str] = set()
    assert not should_describe(FigureInfo(149, 150, 0.02, "a"), seen, **CFG)
    assert not seen
    assert should_describe(FigureInfo(150, 150, 0.02, "a"), seen, **CFG)
