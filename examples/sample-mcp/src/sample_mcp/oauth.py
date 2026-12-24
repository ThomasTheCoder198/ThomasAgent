"""A minimal in-process OAuth 2.1 authorization server for the sample MCP server.

It exists to exercise core's MCP OAuth flow end to end without an external provider: protected resource and
authorization server metadata, dynamic client registration, an authorize endpoint that auto-approves one fixed
test user, and a token endpoint with PKCE (S256) and rotating refresh tokens. State is in memory, so a restart
revokes every client, code and token, which is how the re-authorization path is tested.
"""

import base64
import hashlib
import secrets
from collections.abc import Callable
from dataclasses import dataclass, field
from http import HTTPStatus
from typing import Any
from urllib.parse import urlencode

from starlette.requests import Request
from starlette.responses import JSONResponse, RedirectResponse, Response
from starlette.routing import Route
from starlette.types import ASGIApp, Receive, Scope, Send

MCP_PATH = "/mcp"
PRM_PATH = "/.well-known/oauth-protected-resource"
AS_METADATA_PATH = "/.well-known/oauth-authorization-server"
REGISTER_PATH = "/register"
AUTHORIZE_PATH = "/authorize"
EXCHANGE_PATH = "/token"
SCOPE = "notes"
TOKEN_BYTES = 32
CODE_TTL_SECONDS = 60
PKCE_METHOD = "S256"
GRANT_CODE = "authorization_code"
GRANT_REFRESH = "refresh_token"

# Everything a client must reach without a token: metadata, registration, authorization and the token call.
PUBLIC_PREFIXES = (PRM_PATH, AS_METADATA_PATH, REGISTER_PATH, AUTHORIZE_PATH, EXCHANGE_PATH)


def _token() -> str:
    return secrets.token_urlsafe(TOKEN_BYTES)


def _error(error: str, description: str = "", status: int = HTTPStatus.BAD_REQUEST) -> JSONResponse:
    body = {"error": error}
    if description:
        body["error_description"] = description
    return JSONResponse(body, status_code=status, headers={"Cache-Control": "no-store"})


def pkce_challenge(verifier: str) -> str:
    digest = hashlib.sha256(verifier.encode()).digest()
    return base64.urlsafe_b64encode(digest).rstrip(b"=").decode()


@dataclass
class _Client:
    redirect_uris: list[str]


@dataclass
class _Code:
    client_id: str
    redirect_uri: str
    challenge: str
    expires_at: float


@dataclass
class _Grant:
    client_id: str
    expires_at: float


@dataclass
class OAuthServer:
    """One authorization server and its token store; `public_url` is the issuer and the resource's origin."""

    public_url: str
    token_ttl: int
    clock: Callable[[], float]
    clients: dict[str, _Client] = field(default_factory=dict)
    codes: dict[str, _Code] = field(default_factory=dict)
    access: dict[str, _Grant] = field(default_factory=dict)
    refresh: dict[str, str] = field(default_factory=dict)

    @property
    def resource(self) -> str:
        return self.public_url + MCP_PATH

    @property
    def challenge(self) -> str:
        return f'Bearer resource_metadata="{self.public_url}{PRM_PATH}{MCP_PATH}"'

    def routes(self) -> list[Route]:
        return [
            Route(PRM_PATH, self.protected_resource),
            Route(PRM_PATH + MCP_PATH, self.protected_resource),
            Route(AS_METADATA_PATH, self.authorization_server),
            Route(REGISTER_PATH, self.register, methods=["POST"]),
            Route(AUTHORIZE_PATH, self.authorize),
            Route(EXCHANGE_PATH, self.token, methods=["POST"]),
        ]

    def valid_access(self, bearer: str) -> bool:
        grant = self.access.get(bearer)
        return grant is not None and self.clock() < grant.expires_at

    async def protected_resource(self, request: Request) -> JSONResponse:
        return JSONResponse(
            {
                "resource": self.resource,
                "authorization_servers": [self.public_url],
                "scopes_supported": [SCOPE],
            }
        )

    async def authorization_server(self, request: Request) -> JSONResponse:
        return JSONResponse(
            {
                "issuer": self.public_url,
                "authorization_endpoint": self.public_url + AUTHORIZE_PATH,
                "token_endpoint": self.public_url + EXCHANGE_PATH,
                "registration_endpoint": self.public_url + REGISTER_PATH,
                "scopes_supported": [SCOPE],
                "response_types_supported": ["code"],
                "grant_types_supported": [GRANT_CODE, GRANT_REFRESH],
                "token_endpoint_auth_methods_supported": ["none"],
                "code_challenge_methods_supported": [PKCE_METHOD],
            }
        )

    async def register(self, request: Request) -> JSONResponse:
        try:
            body: Any = await request.json()
        except ValueError:
            return _error("invalid_client_metadata", "body is not JSON")
        uris = body.get("redirect_uris") if isinstance(body, dict) else None
        if not isinstance(uris, list) or not uris or not all(isinstance(uri, str) and uri for uri in uris):
            return _error("invalid_redirect_uri", "redirect_uris must be a non-empty list")
        client_id = "sample-" + _token()
        self.clients[client_id] = _Client(redirect_uris=list(uris))
        return JSONResponse(
            {
                "client_id": client_id,
                "redirect_uris": uris,
                "token_endpoint_auth_method": "none",
                "grant_types": [GRANT_CODE, GRANT_REFRESH],
                "response_types": ["code"],
            },
            status_code=HTTPStatus.CREATED,
        )

    async def authorize(self, request: Request) -> Response:
        """Auto-approves the fixed test user: there is no login page to drive in a test."""
        query = request.query_params
        client = self.clients.get(query.get("client_id", ""))
        redirect_uri = query.get("redirect_uri", "")
        # A bad client or redirect is shown, never redirected to: the URI is not trusted yet.
        if client is None or redirect_uri not in client.redirect_uris:
            return _error("invalid_request", "unknown client or redirect_uri")
        state = query.get("state", "")

        def back(**params: str) -> RedirectResponse:
            extra = {"state": state} if state else {}
            return RedirectResponse(
                f"{redirect_uri}?{urlencode({**params, **extra})}", status_code=HTTPStatus.FOUND
            )

        if query.get("response_type") != "code":
            return back(error="unsupported_response_type")
        challenge = query.get("code_challenge", "")
        if not challenge or query.get("code_challenge_method") != PKCE_METHOD:
            return back(error="invalid_request", error_description="PKCE S256 is required")
        code = _token()
        self.codes[code] = _Code(query["client_id"], redirect_uri, challenge, self.clock() + CODE_TTL_SECONDS)
        return back(code=code)

    async def token(self, request: Request) -> JSONResponse:
        form = await request.form()
        grant = str(form.get("grant_type", ""))
        client_id = str(form.get("client_id", ""))
        if client_id not in self.clients:
            return _error("invalid_client", status=HTTPStatus.UNAUTHORIZED)
        if grant == GRANT_CODE:
            return self._exchange_code(form, client_id)
        if grant == GRANT_REFRESH:
            return self._exchange_refresh_token(form, client_id)
        return _error("unsupported_grant_type")

    def _exchange_code(self, form: Any, client_id: str) -> JSONResponse:
        stored = self.codes.pop(
            str(form.get("code", "")), None
        )  # single use, even when the checks below fail
        verifier = str(form.get("code_verifier", ""))
        valid = (
            stored is not None
            and stored.client_id == client_id
            and stored.redirect_uri == str(form.get("redirect_uri", ""))
            and self.clock() < stored.expires_at
            and secrets.compare_digest(pkce_challenge(verifier), stored.challenge)
        )
        if not valid:
            return _error("invalid_grant")
        return self._issue(client_id)

    def _exchange_refresh_token(self, form: Any, client_id: str) -> JSONResponse:
        owner = self.refresh.pop(str(form.get("refresh_token", "")), None)  # rotated on every use
        if owner != client_id:
            return _error("invalid_grant")
        return self._issue(client_id)

    def _issue(self, client_id: str) -> JSONResponse:
        access, refresh = _token(), _token()
        self.access[access] = _Grant(client_id, self.clock() + self.token_ttl)
        self.refresh[refresh] = client_id
        return JSONResponse(
            {
                "access_token": access,
                "token_type": "Bearer",
                "expires_in": self.token_ttl,
                "refresh_token": refresh,
                "scope": SCOPE,
            },
            headers={"Cache-Control": "no-store"},
        )


class OAuthBearer:
    """Rejects an MCP request without a live access token, with the RFC 9728 challenge core discovers from."""

    def __init__(self, app: ASGIApp, server: OAuthServer, exempt: tuple[str, ...]) -> None:
        self.app = app
        self.server = server
        self.exempt = exempt

    async def __call__(self, scope: Scope, receive: Receive, send: Send) -> None:
        if scope["type"] == "http" and not scope["path"].startswith(self.exempt):
            header = Request(scope).headers.get("authorization", "")
            scheme, _, bearer = header.partition(" ")
            if scheme.lower() != "bearer" or not self.server.valid_access(bearer.strip()):
                response = JSONResponse(
                    {"error": "unauthorized"},
                    status_code=HTTPStatus.UNAUTHORIZED,
                    headers={"WWW-Authenticate": self.server.challenge},
                )
                await response(scope, receive, send)
                return
        await self.app(scope, receive, send)
