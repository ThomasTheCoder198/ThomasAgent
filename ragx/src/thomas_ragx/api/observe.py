"""The one request boundary of the API: request id, root span, RED metrics and the access log."""

from collections.abc import Awaitable, Callable
from contextlib import AbstractContextManager, nullcontext
from time import perf_counter
from typing import Any, Final

import structlog
from fastapi import FastAPI, Request, Response
from opentelemetry.metrics import Meter
from opentelemetry.propagate import extract
from opentelemetry.trace import INVALID_SPAN, Span, StatusCode, Tracer

from thomas_ragx.platform.constants import HTTP_STATUS_CLIENT_ERROR, HTTP_STATUS_SERVER_ERROR
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError
from thomas_ragx.platform.http_response import error_response
from thomas_ragx.platform.request_id import (
    REQUEST_ID_HEADER,
    REQUEST_ID_SOURCE_GENERATED,
    accept_request_id,
)
from thomas_ragx.platform.request_state import STATE_JTI, STATE_ORG_ID, STATE_TOOL
from thomas_ragx.platform.timing import elapsed_ms
from thomas_ragx.platform.tracing import (
    ATTR_ORG_ID,
    ATTR_REQUEST_ID,
    ATTR_SPAN_KIND,
    ATTR_TOOL,
    RAGX_TRACE_ID_HEADER,
    SPAN_KIND_CHAIN,
    format_trace_id,
    is_traced_http_path,
)
from thomas_ragx.worker.metrics import HTTP_DURATION_NAME, HTTP_REQUESTS_NAME

ROUTE_UNMATCHED: Final = "unmatched"
ACCESS_LOG_EVENT: Final = "request completed"
HTTP_METRIC_METHOD: Final = "method"
HTTP_METRIC_ROUTE: Final = "route"
HTTP_METRIC_STATUS: Final = "status"


def _route_pattern(request: Request) -> str:
    path = getattr(request.scope.get("route"), "path", None)
    return path if isinstance(path, str) else ROUTE_UNMATCHED


def _caller_fields(request: Request) -> dict[str, str]:
    fields: dict[str, str] = {}
    for name in (STATE_ORG_ID, STATE_JTI, STATE_TOOL):
        value = getattr(request.state, name, None)
        if isinstance(value, str):
            fields[name] = value
    return fields


def _log_completed(logger: Any, status: int, fields: dict[str, object]) -> None:
    if status >= HTTP_STATUS_SERVER_ERROR:
        logger.error(ACCESS_LOG_EVENT, **fields)
    elif status >= HTTP_STATUS_CLIENT_ERROR:
        logger.warning(ACCESS_LOG_EVENT, **fields)
    else:
        logger.info(ACCESS_LOG_EVENT, **fields)


def _request_id_fields(sent: str | None, rejected: bool) -> dict[str, object]:
    if rejected:
        return {"request_id_source": REQUEST_ID_SOURCE_GENERATED, "client_request_id_rejected": True}
    if not sent:
        return {"request_id_source": REQUEST_ID_SOURCE_GENERATED}
    return {}


def install_request_observer(app: FastAPI, tracer: Tracer, meter: Meter) -> None:
    http_requests = meter.create_counter(HTTP_REQUESTS_NAME)
    http_duration = meter.create_histogram(HTTP_DURATION_NAME, unit="s")

    @app.middleware("http")
    async def observe_request(
        request: Request, call_next: Callable[[Request], Awaitable[Response]]
    ) -> Response:
        started = perf_counter()
        sent = request.headers.get(REQUEST_ID_HEADER)
        request_id, rejected = accept_request_id(sent)
        request.state.request_id = request_id
        span_scope: AbstractContextManager[Span] = (
            tracer.start_as_current_span(
                "rag.http.request",
                context=extract(dict(request.headers)),
                record_exception=False,
                set_status_on_exception=False,
                attributes={ATTR_REQUEST_ID: request_id, ATTR_SPAN_KIND: SPAN_KIND_CHAIN},
            )
            if is_traced_http_path(request.url.path)
            else nullcontext(INVALID_SPAN)
        )
        with (
            span_scope as span,
            structlog.contextvars.bound_contextvars(request_id=request_id),
        ):
            logger = structlog.get_logger(__name__)
            try:
                response = await call_next(request)
            except Exception as exc:
                # Exception messages may contain secrets, so only the type is recorded.
                logger.error("unhandled error", error_type=type(exc).__name__)  # noqa: TRY400
                response = error_response(request, AppError(ErrorCode.INTERNAL_ERROR))
            duration_seconds = perf_counter() - started
            http_attributes = {
                HTTP_METRIC_METHOD: request.method,
                HTTP_METRIC_ROUTE: _route_pattern(request),
                HTTP_METRIC_STATUS: response.status_code,
            }
            http_requests.add(1, http_attributes)
            http_duration.record(duration_seconds, http_attributes)
            if response.status_code >= HTTP_STATUS_SERVER_ERROR:
                span.set_status(StatusCode.ERROR)
            caller = _caller_fields(request)
            if org_id := caller.get(STATE_ORG_ID):
                span.set_attribute(ATTR_ORG_ID, org_id)
            if tool := caller.get(STATE_TOOL):
                span.set_attribute(ATTR_TOOL, tool)
            _log_completed(
                logger,
                response.status_code,
                {
                    "method": request.method,
                    "route": _route_pattern(request),
                    "status": response.status_code,
                    "duration_ms": elapsed_ms(started),
                    **caller,
                    **_request_id_fields(sent, rejected),
                },
            )
        response.headers[REQUEST_ID_HEADER] = request_id
        if span.get_span_context().is_valid:
            response.headers[RAGX_TRACE_ID_HEADER] = format_trace_id(span.get_span_context().trace_id)
        return response
