import json
from datetime import UTC, datetime, timedelta
from decimal import Decimal

import pytest
from typer.testing import CliRunner

from thomas_ragx import cli
from thomas_ragx.providers.usage_report import parse_since, render_json, render_text
from thomas_ragx.providers.usage_repository import ReportGroup

NOW = datetime(2026, 12, 5, 12, 0, tzinfo=UTC)


def _group(
    operation: str = "embedding",
    cost_source: str = "provider",
    rows: int = 2,
    unknown: int = 0,
    cost: str = "0.0000004",
    model: str = "openai/text-embedding-3-small",
    kind: str = "openrouter",
) -> ReportGroup:
    return ReportGroup(operation, model, kind, cost_source, rows, unknown, Decimal(cost))


@pytest.mark.parametrize(
    "text, expected",
    [
        ("1h", NOW - timedelta(hours=1)),
        ("30m", NOW - timedelta(minutes=30)),
        ("7d", NOW - timedelta(days=7)),
        ("2w", NOW - timedelta(weeks=2)),
        ("2026-12-01", datetime(2026, 12, 1, tzinfo=UTC)),
        ("2026-12-01T08:30:00", datetime(2026, 12, 1, 8, 30, tzinfo=UTC)),
        ("2026-12-01T08:30:00+07:00", datetime(2026, 12, 1, 1, 30, tzinfo=UTC)),
    ],
)
def test_since_accepts_durations_and_iso_dates(text: str, expected: datetime) -> None:
    assert parse_since(text, NOW) == expected


@pytest.mark.parametrize("text", ["", "yesterday", "0h", "-1h", "1x", "2026-13-40"])
def test_since_rejects_what_it_cannot_read(text: str) -> None:
    with pytest.raises(ValueError, match="since"):
        parse_since(text, NOW)


def test_text_report_prints_unknown_rows_next_to_every_cost_and_in_the_total() -> None:
    groups = [
        _group(),
        _group("rerank", "unknown", rows=3, unknown=3, cost="0", model="cohere/rerank", kind="cohere"),
    ]
    text = render_text(groups, since=NOW - timedelta(hours=1), until=None, org="org-a")
    assert "known_cost_usd=0.0000004000" in text
    assert "unknown_rows=3" in text
    total = [line for line in text.splitlines() if line.startswith("TOTAL")]
    assert total == ["TOTAL known_cost_usd=0.0000004000 rows=5 unknown_rows=3"]
    assert "org-a" in text


def test_the_total_line_always_carries_the_unknown_count_even_when_it_is_zero() -> None:
    text = render_text([_group()], since=NOW, until=None, org=None)
    assert "TOTAL known_cost_usd=0.0000004000 rows=2 unknown_rows=0" in text.splitlines()


def test_an_empty_window_still_prints_a_total_with_zero_rows() -> None:
    text = render_text([], since=NOW, until=None, org=None)
    assert "TOTAL known_cost_usd=0.0000000000 rows=0 unknown_rows=0" in text.splitlines()


def test_json_report_keeps_costs_as_exact_strings_and_a_total_with_unknown_rows() -> None:
    payload = json.loads(render_json([_group(), _group("rerank", "unknown", 1, 1, "0")], NOW, NOW, "org-a"))
    assert payload["org"] == "org-a" and payload["until"] == NOW.isoformat()
    assert payload["groups"][0] == {
        "operation": "embedding",
        "model": "openai/text-embedding-3-small",
        "providerKind": "openrouter",
        "costSource": "provider",
        "rows": 2,
        "unknownRows": 0,
        "knownCostUsd": "0.0000004000",
    }
    assert payload["total"] == {"knownCostUsd": "0.0000004000", "rows": 3, "unknownRows": 1}


def test_the_command_rejects_a_bad_since_without_touching_the_database(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    monkeypatch.setenv("RAG_MINIO_ACCESS_KEY", "a")
    monkeypatch.setenv("RAG_MINIO_SECRET_KEY", "s")
    cli.load_config.cache_clear()

    async def forbidden(*_: object) -> None:
        raise AssertionError("must not query")

    monkeypatch.setattr(cli, "_usage_report", forbidden)
    try:
        result = CliRunner().invoke(cli.app, ["usage", "report", "--since", "soon"])
    finally:
        cli.load_config.cache_clear()
    assert result.exit_code != 0


def test_the_command_prints_what_the_report_returns(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("RAG_MINIO_ACCESS_KEY", "a")
    monkeypatch.setenv("RAG_MINIO_SECRET_KEY", "s")
    cli.load_config.cache_clear()
    seen: dict[str, object] = {}

    async def fake(config: object, since: datetime, until: object, org: object) -> list[ReportGroup]:
        seen.update(since=since, until=until, org=org)
        return [_group()]

    monkeypatch.setattr(cli, "_usage_report", fake)
    try:
        result = CliRunner().invoke(
            cli.app, ["usage", "report", "--since", "2026-12-01", "--org", "org-a", "--json"]
        )
    finally:
        cli.load_config.cache_clear()
    assert result.exit_code == 0, result.output
    assert seen["org"] == "org-a" and seen["since"] == datetime(2026, 12, 1, tzinfo=UTC)
    assert json.loads(result.output)["total"]["unknownRows"] == 0
