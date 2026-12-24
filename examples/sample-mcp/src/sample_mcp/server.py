import json
import time
from collections.abc import AsyncIterator, Callable
from contextlib import asynccontextmanager
from datetime import UTC, datetime
from http import HTTPStatus
from secrets import compare_digest
from typing import Any, Literal, Self

from mcp.server import MCPServer
from mcp.types import CallToolResult, TextContent, ToolAnnotations
from pydantic import model_validator
from pydantic_settings import BaseSettings, SettingsConfigDict
from starlette.applications import Starlette
from starlette.requests import Request
from starlette.responses import JSONResponse
from starlette.routing import Route
from starlette.types import ASGIApp, Receive, Scope, Send

from sample_mcp.notes import Notes
from sample_mcp.oauth import PUBLIC_PREFIXES, OAuthBearer, OAuthServer

SERVER_NAME = "sample-mcp"
SERVER_VERSION = "0.1.0"
BIND_HOST = "0.0.0.0"  # noqa: S104 -- the container must accept core-network traffic.
DEFAULT_PUBLIC_URL = "http://sample-mcp:8200"
DEFAULT_TOKEN_TTL_SECONDS = 60
HEALTH_PATH = "/healthz"
API_KEY_HEADER = "x-api-key"
SEARCH_V1 = "Search in-memory notes by case-insensitive title substring."
SEARCH_V2 = "Search all in-memory note titles using a case-insensitive substring (v2)."
FAIL_MESSAGE = "Synthetic tool failure requested."
MISSING_NOTE_MESSAGE = "The synthetic note does not exist."


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_prefix="SAMPLE_MCP_", env_file=None)

    auth: Literal["none", "header", "oauth"] = "none"
    api_key: str = ""
    # OAuth mode: the issuer and resource origin the metadata names. Core must reach exactly this URL, so the
    # compose default is the service name; a host run overrides it.
    public_url: str = DEFAULT_PUBLIC_URL
    token_ttl: int = DEFAULT_TOKEN_TTL_SECONDS
    toolset: Literal["v1", "v2"] = "v1"
    sse: bool = False

    @model_validator(mode="after")
    def check_auth_settings(self) -> Self:
        if self.auth == "header" and not self.api_key:
            raise ValueError("SAMPLE_MCP_API_KEY is required for header authentication")
        if self.auth == "oauth" and (
            self.token_ttl < 1 or not self.public_url.startswith(("http://", "https://"))
        ):
            raise ValueError("SAMPLE_MCP_TOKEN_TTL must be >= 1 and SAMPLE_MCP_PUBLIC_URL an http(s) URL")
        return self


class HeaderAuth:
    def __init__(self, app: ASGIApp, api_key: str) -> None:
        self.app = app
        self.api_key = api_key.encode()

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        if scope["type"] == "http" and scope["path"] != HEALTH_PATH:
            supplied = Request(scope).headers.get(API_KEY_HEADER, "").encode()
            if not compare_digest(supplied, self.api_key):
                denied = JSONResponse({"error": "unauthorized"}, status_code=HTTPStatus.UNAUTHORIZED)
                await denied(scope, receive, send)
                return
        await self.app(scope, receive, send)


def structured_result(payload: dict[str, Any]) -> CallToolResult:
    return CallToolResult(
        content=[TextContent(type="text", text=json.dumps(payload))],
        structured_content=payload,
    )


def tool_error(message: str) -> CallToolResult:
    return CallToolResult(content=[TextContent(type="text", text=message)], is_error=True)


def create_app(settings: Settings | None = None, clock: Callable[[], float] = time.monotonic) -> Starlette:
    config = settings if settings is not None else Settings()
    notes = Notes()
    mcp = MCPServer(SERVER_NAME, version=SERVER_VERSION)

    @mcp.tool(annotations=ToolAnnotations(read_only_hint=True))
    def get_time() -> CallToolResult:
        """Return the current UTC time."""
        return structured_result({"utc": datetime.now(UTC).isoformat()})

    @mcp.tool(
        description=SEARCH_V2 if config.toolset == "v2" else SEARCH_V1,
        annotations=ToolAnnotations(read_only_hint=True),
    )
    def search_notes(query: str) -> CallToolResult:
        return structured_result({"notes": notes.search(query)})

    @mcp.tool()
    def add_note(title: str) -> CallToolResult:
        """Add a synthetic note to this process's memory."""
        return structured_result(dict(notes.add(title)))

    @mcp.tool(annotations=ToolAnnotations(destructive_hint=True))
    def delete_note(id: str) -> CallToolResult:
        """Delete one synthetic note by its id."""
        if not notes.delete(id):
            return tool_error(MISSING_NOTE_MESSAGE)
        return structured_result({"deleted": True, "id": id})

    @mcp.tool()
    def fail() -> CallToolResult:
        """Always return a synthetic tool error."""
        return tool_error(FAIL_MESSAGE)

    @mcp.tool(annotations=ToolAnnotations(read_only_hint=True))
    def table_demo() -> CallToolResult:
        """Return a synthetic table for declarative widget testing."""
        return structured_result(
            {
                "ui": {
                    "type": "table",
                    "columns": [{"key": "title", "label": "Title"}],
                    "rows": [{"title": "Synthetic example"}],
                }
            }
        )

    if config.toolset == "v2":

        @mcp.tool(annotations=ToolAnnotations(read_only_hint=True))
        def export_notes() -> CallToolResult:
            """Export all synthetic notes from memory."""
            return structured_result({"notes": notes.all()})

    async def healthz(request: Request) -> JSONResponse:
        return JSONResponse({"status": "ok", "notes": len(notes)})

    http_app = mcp.streamable_http_app(json_response=True, stateless_http=True, host=BIND_HOST)

    @asynccontextmanager
    async def lifespan(app: Starlette) -> AsyncIterator[None]:
        async with mcp.session_manager.run():
            yield

    # Both transports share tools and state; the HTTP session manager must run even when SSE is enabled.
    routes = [Route(HEALTH_PATH, healthz), *http_app.routes]
    oauth = (
        OAuthServer(config.public_url.rstrip("/"), config.token_ttl, clock)
        if config.auth == "oauth"
        else None
    )
    if oauth is not None:
        routes.extend(oauth.routes())
    if config.sse:
        routes.extend(mcp.sse_app(host=BIND_HOST).routes)
    app = Starlette(routes=routes, lifespan=lifespan)
    if config.auth == "header":
        app.add_middleware(HeaderAuth, api_key=config.api_key)
    if oauth is not None:
        app.add_middleware(OAuthBearer, server=oauth, exempt=(HEALTH_PATH, *PUBLIC_PREFIXES))
    return app
