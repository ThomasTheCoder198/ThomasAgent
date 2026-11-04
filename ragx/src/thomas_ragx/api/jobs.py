from datetime import UTC
from time import perf_counter
from typing import Annotated, Any, Final

import structlog
from fastapi import Path, Query, Request, Response, status

from thomas_ragx.api.routing import api_router
from thomas_ragx.auth.caller import Caller
from thomas_ragx.auth.dependencies import JobsAdminCaller
from thomas_ragx.db.outbox import KNOWN_STREAMS
from thomas_ragx.db.pool import Pool
from thomas_ragx.kb.dto import CamelModel
from thomas_ragx.kb.file_repository import count_by_status
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.http_response import page_body, request_id_of, success_body
from thomas_ragx.platform.pagination import page_params
from thomas_ragx.platform.timing import UTC_OFFSET_SUFFIX, UTC_SUFFIX, elapsed_ms
from thomas_ragx.resources import Resources
from thomas_ragx.worker.dead_letters import DeadLetterAdmin, dead_letter_cursor, decode_dead_letter_cursor

router = api_router("/v1/jobs")
FIELD_REPLAYED: Final = "replayed"
FIELD_BY_STATUS: Final = "byStatus"
FIELD_OLDEST_PENDING_AT: Final = "oldestPendingAt"
log = structlog.get_logger(__name__)


class DeadLetterReplay(CamelModel):
    stream: str
    entry_ids: list[str] | None


def _validate_stream(stream: str | None) -> str | None:
    if stream is not None and stream not in KNOWN_STREAMS:
        raise AppError(ErrorCode.VALIDATION_FAILED)
    return stream


def _admin(request: Request) -> DeadLetterAdmin:
    resources: Resources = request.app.state.resources
    return DeadLetterAdmin(resources.redis)


def _log_boundary(event: str, started: float, request: Request, caller: Caller, count: int) -> None:
    log.info(
        event,
        request_id=request_id_of(request),
        org_id=caller.org_id,
        duration_ms=elapsed_ms(started),
        count=count,
    )


@router.get("/dead-letters")
async def list_dead_letters(
    request: Request,
    caller: JobsAdminCaller,
    stream: Annotated[str | None, Query()] = None,
    cursor: Annotated[str | None, Query()] = None,
    limit: Annotated[int | None, Query()] = None,
) -> dict[str, Any]:
    started = perf_counter()
    selected_stream = _validate_stream(stream)
    streams = (selected_stream,) if selected_stream else KNOWN_STREAMS
    configured_limit = request.app.state.config.jobs_dead_letter_page_limit
    params = page_params(cursor, limit, default=configured_limit, maximum=configured_limit)
    after = decode_dead_letter_cursor(params.cursor) if params.cursor else None
    data, more = await _admin(request).list(caller.org_id, streams, params.limit, after)
    _log_boundary("dead letters listed", started, request, caller, len(data))
    return page_body(
        data, request_id_of(request), dead_letter_cursor(data[-1]) if more else None, params.limit
    )


@router.post("/dead-letters/replay")
async def replay_dead_letters(
    body: DeadLetterReplay, request: Request, caller: JobsAdminCaller
) -> dict[str, Any]:
    started = perf_counter()
    _validate_stream(body.stream)
    replayed = await _admin(request).replay(body.stream, body.entry_ids, caller.org_id)
    _log_boundary("dead letters replayed", started, request, caller, replayed)
    return success_body({FIELD_REPLAYED: replayed}, request_id_of(request))


@router.delete("/dead-letters/{stream}/{entry_id}", status_code=status.HTTP_204_NO_CONTENT)
async def discard_dead_letter(
    stream: Annotated[str, Path()], entry_id: str, request: Request, caller: JobsAdminCaller
) -> Response:
    started = perf_counter()
    _validate_stream(stream)
    discarded = await _admin(request).discard(stream, entry_id, caller.org_id)
    if not discarded:
        raise AppError(ErrorCode.DEAD_LETTER_NOT_FOUND)
    _log_boundary("dead letter discarded", started, request, caller, 1)
    return Response(status_code=status.HTTP_204_NO_CONTENT)


@router.get("/ingest-summary")
async def ingest_summary(request: Request, caller: JobsAdminCaller) -> dict[str, Any]:
    started = perf_counter()
    pool: Pool = request.app.state.resources.pool
    async with pool.connection() as conn:
        counts, oldest_pending = await count_by_status(conn, caller.org_id)
    total = sum(counts.values())
    oldest_at = (
        oldest_pending.astimezone(UTC).isoformat().replace(UTC_OFFSET_SUFFIX, UTC_SUFFIX)
        if oldest_pending is not None
        else None
    )
    data = {FIELD_BY_STATUS: counts, FIELD_OLDEST_PENDING_AT: oldest_at}
    _log_boundary("ingest summary read", started, request, caller, total)
    return success_body(data, request_id_of(request))
