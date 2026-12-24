import json
import logging
import time
import urllib.request
from collections.abc import Awaitable, Callable
from contextvars import ContextVar
from datetime import UTC, datetime
from threading import Lock
from typing import Annotated, Any

from fastapi import Depends, FastAPI, Header, Request, status
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse, PlainTextResponse

from sample_app.auth import JWKSFetcher, TokenVerifier, Unauthorized
from sample_app.constants import (
    CREATE_NOTE,
    ECHO_TIME,
    IDEMPOTENCY_KEY_LENGTH,
    JWKS_TIMEOUT_SECONDS,
    MILLISECONDS_PER_SECOND,
    REQUEST_ID_HEADER,
    UNAUTHORIZED,
    VALIDATION_FAILED,
)
from sample_app.notes import EchoInput, NoteInput, NoteStore
from sample_app.settings import Settings


def create_app(settings: Settings, jwks_fetcher: JWKSFetcher | None = None) -> FastAPI:
    app = FastAPI()
    logger = logging.getLogger("uvicorn.error.sample_app")
    notes = NoteStore()
    request_id: ContextVar[str] = ContextVar("request_id", default="")
    # Labels come from matched route templates, never from tokens or request ids.
    metrics: dict[tuple[str, int], tuple[int, float]] = {}
    metrics_lock = Lock()

    def record_metric(route: str, code: int, duration: float) -> None:
        with metrics_lock:
            count, total = metrics.get((route, code), (0, 0.0))
            metrics[(route, code)] = (count + 1, total + duration)

    def fetch_jwks() -> dict[str, Any]:
        started = time.monotonic()
        outcome = "error"
        try:
            request = urllib.request.Request(  # noqa: S310 -- operator-configured core JWKS endpoint
                settings.jwks_url, headers={REQUEST_ID_HEADER: request_id.get()}
            )
            with urllib.request.urlopen(request, timeout=JWKS_TIMEOUT_SECONDS) as response:  # noqa: S310
                data: dict[str, Any] = json.load(response)
            outcome = "success"
            return data
        finally:
            duration = time.monotonic() - started
            record_metric(
                "jwks",
                status.HTTP_200_OK if outcome == "success" else status.HTTP_503_SERVICE_UNAVAILABLE,
                duration,
            )
            logger.info(
                json.dumps(
                    {
                        "event": "jwks.fetch",
                        "request_id": request_id.get(),
                        "outcome": outcome,
                        "duration_ms": duration * MILLISECONDS_PER_SECOND,
                    }
                )
            )

    verifier = TokenVerifier(settings, jwks_fetcher or fetch_jwks)

    @app.middleware("http")
    async def observe(request: Request, call_next: Callable[[Request], Awaitable[Any]]) -> Any:
        started = time.monotonic()
        context_token = request_id.set(request.headers.get(REQUEST_ID_HEADER, ""))
        try:
            response = await call_next(request)
        finally:
            request_id.reset(context_token)
        duration = time.monotonic() - started
        route = request.scope.get("route")
        path = route.path if route else "unmatched"
        record_metric(path, response.status_code, duration)
        logger.info(
            json.dumps(
                {
                    "event": "http.request",
                    "request_id": request.headers.get(REQUEST_ID_HEADER, ""),
                    "route": path,
                    "status": response.status_code,
                    "duration_ms": duration * MILLISECONDS_PER_SECOND,
                }
            )
        )
        return response

    @app.exception_handler(Unauthorized)
    async def unauthorized(request: Request, exc: Unauthorized) -> JSONResponse:
        return JSONResponse(
            status_code=status.HTTP_401_UNAUTHORIZED,
            content={"error": {"code": UNAUTHORIZED, "message": "Invalid App token."}},
        )

    @app.exception_handler(RequestValidationError)
    async def invalid_input(request: Request, exc: RequestValidationError) -> JSONResponse:
        return JSONResponse(
            status_code=status.HTTP_400_BAD_REQUEST,
            content={"error": {"code": VALIDATION_FAILED, "message": "Invalid tool input."}},
        )

    def authorize(request: Request) -> dict[str, Any]:
        scheme, _, token = request.headers.get("Authorization", "").partition(" ")
        if scheme.lower() != "bearer" or not token:
            raise Unauthorized
        return verifier.verify(token, request.url.path.rsplit("/", 1)[-1])

    @app.post(f"/tools/{ECHO_TIME}")
    def echo_time(
        body: EchoInput, claims: Annotated[dict[str, Any], Depends(authorize)]
    ) -> dict[str, object]:
        now = datetime.now(UTC).isoformat().replace("+00:00", "Z")
        return {"time": now, "note": body.note, "_thomas": {"modelOutput": f"UTC time is {now}."}}

    @app.post(f"/tools/{CREATE_NOTE}")
    def create_note(
        body: NoteInput,
        claims: Annotated[dict[str, Any], Depends(authorize)],
        idempotency_key: Annotated[
            str,
            Header(
                min_length=IDEMPOTENCY_KEY_LENGTH, max_length=IDEMPOTENCY_KEY_LENGTH, pattern="^[0-9a-f]+$"
            ),
        ],
    ) -> dict[str, object]:
        return notes.create(claims["oid"], idempotency_key, body)

    @app.get("/healthz")
    def healthz() -> dict[str, object]:
        return {"status": "ok", "notes": notes.count()}

    @app.get("/metrics", response_class=PlainTextResponse)
    async def prometheus_metrics() -> str:
        lines = []
        with metrics_lock:
            snapshot = list(metrics.items())
        for (route, code), (count, duration) in snapshot:
            labels = f'route="{route}",status="{code}"'
            lines.extend(
                [
                    f"sample_app_requests_total{{{labels}}} {count}",
                    f"sample_app_request_duration_seconds_sum{{{labels}}} {duration}",
                    f"sample_app_request_duration_seconds_count{{{labels}}} {count}",
                ]
            )
        return "\n".join(lines) + "\n"

    return app


app = create_app(Settings())
