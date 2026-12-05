import json
import re
from collections.abc import Sequence
from datetime import UTC, datetime, timedelta
from decimal import Decimal
from typing import Final

from thomas_ragx.providers.usage_repository import ReportGroup

DURATION: Final = re.compile(r"^(\d+)([mhdw])$")
DURATION_UNITS: Final = {
    "m": timedelta(minutes=1),
    "h": timedelta(hours=1),
    "d": timedelta(days=1),
    "w": timedelta(weeks=1),
}
COST_FORMAT: Final = "{:.10f}"  # the table scale: a $2e-7 embedding call must not print as 0
ALL_ORGS: Final = "all"


def parse_since(value: str, now: datetime) -> datetime:
    """`1h`, `30m`, `7d`, `2w` count back from `now`; else an ISO date or datetime (UTC if naive)."""
    text = value.strip()
    match = DURATION.match(text)
    if match is not None:
        count = int(match.group(1))
        if count > 0:
            return now - count * DURATION_UNITS[match.group(2)]
        raise ValueError(f"since must be positive: {value!r}")
    try:
        parsed = datetime.fromisoformat(text)
    except ValueError:
        raise ValueError(f"since must be a duration like 1h or an ISO date: {value!r}") from None
    return parsed.astimezone(UTC) if parsed.tzinfo else parsed.replace(tzinfo=UTC)


def _cost(value: Decimal) -> str:
    return COST_FORMAT.format(value)


def _totals(groups: Sequence[ReportGroup]) -> tuple[Decimal, int, int]:
    return (
        sum((g.known_cost_usd for g in groups), Decimal(0)),
        sum(g.rows for g in groups),
        sum(g.unknown_rows for g in groups),
    )


def render_text(
    groups: Sequence[ReportGroup], *, since: datetime, until: datetime | None, org: str | None
) -> str:
    """Every cost is printed beside its unknown-row count, so no figure reads as a complete spend."""
    window = f"{since.isoformat()} .. {until.isoformat() if until else 'now'}"
    lines = [f"provider usage {window} org={org or ALL_ORGS}"]
    for g in groups:
        lines.append(
            f"{g.operation} {g.provider_kind} {g.model_name} cost_source={g.cost_source} "
            f"known_cost_usd={_cost(g.known_cost_usd)} rows={g.rows} unknown_rows={g.unknown_rows}"
        )
    cost, rows, unknown = _totals(groups)
    lines.append(f"TOTAL known_cost_usd={_cost(cost)} rows={rows} unknown_rows={unknown}")
    return "\n".join(lines)


def render_json(
    groups: Sequence[ReportGroup], since: datetime, until: datetime | None, org: str | None
) -> str:
    cost, rows, unknown = _totals(groups)
    return json.dumps(
        {
            "since": since.isoformat(),
            "until": until.isoformat() if until else None,
            "org": org,
            "groups": [
                {
                    "operation": g.operation,
                    "model": g.model_name,
                    "providerKind": g.provider_kind,
                    "costSource": g.cost_source,
                    "rows": g.rows,
                    "unknownRows": g.unknown_rows,
                    "knownCostUsd": _cost(g.known_cost_usd),
                }
                for g in groups
            ],
            "total": {"knownCostUsd": _cost(cost), "rows": rows, "unknownRows": unknown},
        },
        indent=2,
    )
