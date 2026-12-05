from collections.abc import Sequence
from dataclasses import dataclass
from datetime import datetime
from decimal import Decimal
from typing import Final
from uuid import UUID

from psycopg import AsyncConnection
from psycopg.rows import DictRow

type Connection = AsyncConnection[DictRow]

COST_SOURCE_PROVIDER: Final = "provider"
COST_SOURCE_PRICE_TABLE: Final = "price_table"
COST_SOURCE_UNKNOWN: Final = "unknown"

INSERT_ROW: Final = (
    b"INSERT INTO provider_usage (org_id, kb_id, file_id, conversation_id, flow, operation, provider_kind, "
    b"model_id, model_name, units, input_tokens, output_tokens, cost_usd, cost_source, outcome, error_code, "
    b"duration_ms, request_id) VALUES (" + b", ".join([b"%s"] * 18) + b")"
)
# Every report query is scoped by the window; the org filter is added only when the operator names one.
REPORT_SELECT: Final = (
    b"SELECT operation, model_name, provider_kind, cost_source, count(*) AS rows, "
    b"count(*) FILTER (WHERE cost_usd IS NULL) AS unknown_rows, "
    b"coalesce(sum(cost_usd), 0) AS known_cost_usd FROM provider_usage WHERE created_at >= %s"
)
REPORT_UNTIL: Final = b" AND created_at < %s"
REPORT_ORG: Final = b" AND org_id = %s"
REPORT_GROUP: Final = (
    b" GROUP BY operation, model_name, provider_kind, cost_source "
    b"ORDER BY operation, provider_kind, model_name, cost_source"
)


@dataclass(frozen=True)
class UsageRow:
    """One provider call; `cost_usd` None is unknown and is stored as NULL, never 0."""

    org_id: str
    flow: str
    operation: str
    provider_kind: str
    model_name: str
    cost_usd: Decimal | None
    cost_source: str
    outcome: str
    kb_id: UUID | None = None
    file_id: UUID | None = None
    conversation_id: UUID | None = None
    model_id: UUID | None = None
    units: int | None = None
    input_tokens: int | None = None
    output_tokens: int | None = None
    error_code: str = ""
    duration_ms: int = 0
    request_id: str = ""


@dataclass(frozen=True)
class ReportGroup:
    operation: str
    model_name: str
    provider_kind: str
    cost_source: str
    rows: int
    unknown_rows: int
    known_cost_usd: Decimal


def _params(row: UsageRow) -> tuple[object, ...]:
    return (
        row.org_id,
        row.kb_id,
        row.file_id,
        row.conversation_id,
        row.flow,
        row.operation,
        row.provider_kind,
        row.model_id,
        row.model_name,
        row.units,
        row.input_tokens,
        row.output_tokens,
        row.cost_usd,
        row.cost_source,
        row.outcome,
        row.error_code,
        row.duration_ms,
        row.request_id,
    )


async def insert_rows(conn: Connection, rows: Sequence[UsageRow]) -> None:
    """One batch per request or job; an empty batch makes no database call."""
    if rows:
        await conn.cursor().executemany(INSERT_ROW, [_params(row) for row in rows])


async def report(
    conn: Connection, *, since: datetime, until: datetime | None, org_id: str | None
) -> list[ReportGroup]:
    query = REPORT_SELECT
    params: list[object] = [since]
    if until is not None:
        query += REPORT_UNTIL
        params.append(until)
    if org_id is not None:
        query += REPORT_ORG
        params.append(org_id)
    rows = await (await conn.execute(query + REPORT_GROUP, params)).fetchall()
    return [ReportGroup(**row) for row in rows]


async def delete_org(conn: Connection, org_id: str) -> int:
    return (await conn.execute(b"DELETE FROM provider_usage WHERE org_id = %s", (org_id,))).rowcount


async def delete_older_than(conn: Connection, cutoff: datetime) -> int:
    return (await conn.execute(b"DELETE FROM provider_usage WHERE created_at < %s", (cutoff,))).rowcount
