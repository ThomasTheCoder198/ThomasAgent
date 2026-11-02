import secrets
from typing import Any
from urllib.parse import parse_qs, urlparse

import pytest
from starlette.testclient import TestClient

from sample_mcp.oauth import pkce_challenge
from sample_mcp.server import Settings, create_app

PUBLIC = "http://sample-mcp:8200"
REDIRECT = "https://core.example/api/v1/mcp/oauth/callback"
TTL = 60
HEADERS = {"Accept": "application/json, text/event-stream"}
LIST_TOOLS = {"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}


class Clock:
    def __init__(self) -> None:
        self.now = 1000.0

    def __call__(self) -> float:
        return self.now


def make() -> tuple[TestClient, Clock]:
    clock = Clock()
    app = create_app(Settings(auth="oauth", public_url=PUBLIC, token_ttl=TTL), clock)
    return TestClient(app, base_url=PUBLIC, follow_redirects=False), clock


def register(client: TestClient) -> str:
    response = client.post(
        "/register",
        json={
            "client_name": "ThomasAgent",
            "redirect_uris": [REDIRECT],
            "token_endpoint_auth_method": "none",
            "grant_types": ["authorization_code", "refresh_token"],
            "response_types": ["code"],
        },
    )
    assert response.status_code == 201, response.text
    return str(response.json()["client_id"])


def authorize(client: TestClient, client_id: str, verifier: str, state: str = "s-1") -> str:
    response = client.get(
        "/authorize",
        params={
            "response_type": "code",
            "client_id": client_id,
            "redirect_uri": REDIRECT,
            "code_challenge": pkce_challenge(verifier),
            "code_challenge_method": "S256",
            "state": state,
            "resource": PUBLIC + "/mcp",
        },
    )
    assert response.status_code == 302, response.text
    target = urlparse(response.headers["location"])
    assert f"{target.scheme}://{target.netloc}{target.path}" == REDIRECT
    query = parse_qs(target.query)
    assert query["state"] == [state]
    return query["code"][0]


def token(client: TestClient, **form: str) -> Any:
    return client.post("/token", data=form)


def connect(client: TestClient) -> tuple[str, str, str]:
    client_id = register(client)
    verifier = secrets.token_urlsafe(48)
    code = authorize(client, client_id, verifier)
    response = token(
        client,
        grant_type="authorization_code",
        code=code,
        redirect_uri=REDIRECT,
        client_id=client_id,
        code_verifier=verifier,
    )
    assert response.status_code == 200, response.text
    body = response.json()
    return client_id, body["access_token"], body["refresh_token"]


def list_tools(client: TestClient, access: str | None) -> Any:
    headers = dict(HEADERS)
    if access is not None:
        headers["Authorization"] = f"Bearer {access}"
    return client.post("/mcp", json=LIST_TOOLS, headers=headers)


def test_unauthenticated_request_gets_the_discovery_challenge() -> None:
    client, _ = make()
    with client:
        response = list_tools(client, None)
        assert response.status_code == 401
        assert response.headers["www-authenticate"] == (
            f'Bearer resource_metadata="{PUBLIC}/.well-known/oauth-protected-resource/mcp"'
        )
        assert list_tools(client, "garbage").status_code == 401
        assert client.get("/healthz").status_code == 200


def test_metadata_chain() -> None:
    client, _ = make()
    with client:
        for path in ("/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource"):
            resource = client.get(path).json()
            assert resource["resource"] == PUBLIC + "/mcp"
            assert resource["authorization_servers"] == [PUBLIC]
        meta = client.get("/.well-known/oauth-authorization-server").json()
        assert meta["issuer"] == PUBLIC
        assert meta["registration_endpoint"] == PUBLIC + "/register"
        assert meta["code_challenge_methods_supported"] == ["S256"]
        assert meta["token_endpoint_auth_methods_supported"] == ["none"]


def test_full_flow_then_tools_list() -> None:
    client, _ = make()
    with client:
        _, access, _ = connect(client)
        response = list_tools(client, access)
        assert response.status_code == 200, response.text
        assert len(response.json()["result"]["tools"]) == 6


def test_registration_requires_redirect_uris_and_authorize_checks_them() -> None:
    client, _ = make()
    with client:
        assert client.post("/register", json={"client_name": "x"}).status_code == 400
        assert client.post("/register", content="nope").status_code == 400
        client_id = register(client)
        params = {"response_type": "code", "client_id": client_id, "redirect_uri": "https://evil.example/cb"}
        assert (
            client.get("/authorize", params=params).status_code == 400
        )  # never redirected to an unregistered URI
        assert client.get("/authorize", params={**params, "client_id": "nope"}).status_code == 400
        ok = {**params, "redirect_uri": REDIRECT, "state": "z"}
        missing_pkce = client.get("/authorize", params=ok)
        assert missing_pkce.status_code == 302
        assert "error=invalid_request" in missing_pkce.headers["location"]


def test_pkce_verifier_must_match_and_a_code_is_single_use() -> None:
    client, _ = make()
    with client:
        client_id = register(client)
        verifier = secrets.token_urlsafe(48)
        code = authorize(client, client_id, verifier)
        form = {"grant_type": "authorization_code", "redirect_uri": REDIRECT, "client_id": client_id}
        wrong = token(client, code=code, code_verifier="not-the-verifier", **form)
        assert wrong.status_code == 400 and wrong.json()["error"] == "invalid_grant"
        # The failed attempt burned the code.
        assert token(client, code=code, code_verifier=verifier, **form).status_code == 400
        fresh = authorize(client, client_id, verifier)
        assert token(client, code=fresh, code_verifier=verifier, **form).status_code == 200
        assert token(client, code=fresh, code_verifier=verifier, **form).status_code == 400
        assert (
            token(client, grant_type="password", client_id=client_id).json()["error"]
            == "unsupported_grant_type"
        )
        assert token(client, grant_type="authorization_code", client_id="nope").status_code == 401


def test_access_token_expires_and_refresh_rotates() -> None:
    client, clock = make()
    with client:
        client_id, access, refresh = connect(client)
        assert list_tools(client, access).status_code == 200
        clock.now += TTL + 1
        assert list_tools(client, access).status_code == 401, "the token lives SAMPLE_MCP_TOKEN_TTL seconds"

        renewed = token(client, grant_type="refresh_token", refresh_token=refresh, client_id=client_id)
        assert renewed.status_code == 200, renewed.text
        body = renewed.json()
        assert body["expires_in"] == TTL
        assert body["access_token"] != access and body["refresh_token"] != refresh
        assert list_tools(client, body["access_token"]).status_code == 200
        reused = token(client, grant_type="refresh_token", refresh_token=refresh, client_id=client_id)
        assert reused.status_code == 400, "a rotated refresh token is dead"
        other = register(client)
        stolen = token(
            client, grant_type="refresh_token", refresh_token=body["refresh_token"], client_id=other
        )
        assert stolen.status_code == 400, "a refresh token belongs to one client"


def test_restart_revokes_everything() -> None:
    first, _ = make()
    with first:
        _, access, _ = connect(first)
    second, _ = make()
    with second:
        assert list_tools(second, access).status_code == 401


def test_other_modes_have_no_oauth_surface() -> None:
    with TestClient(create_app(Settings())) as client:
        assert client.get("/.well-known/oauth-authorization-server").status_code == 404
        assert client.post("/register", json={}).status_code in {404, 405}


@pytest.mark.parametrize("values", [{"token_ttl": 0}, {"public_url": "sample-mcp:8200"}])
def test_invalid_oauth_configuration(values: dict[str, Any]) -> None:
    with pytest.raises(ValueError):
        Settings(auth="oauth", **values)
