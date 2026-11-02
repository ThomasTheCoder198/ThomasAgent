import json
import socket
import threading
import time
from datetime import datetime
from typing import Any

import anyio
import pytest
import uvicorn
from mcp import ClientSession
from mcp.client.sse import sse_client
from starlette.testclient import TestClient

from sample_mcp.server import Settings, create_app

HEADERS = {"Accept": "application/json, text/event-stream"}


def rpc(client: TestClient, method: str, params: dict[str, Any] | None = None) -> dict[str, Any]:
    response = client.post(
        "/mcp",
        json={"jsonrpc": "2.0", "id": 1, "method": method, "params": params or {}},
        headers=HEADERS,
    )
    assert response.status_code == 200, response.text
    return dict(response.json()["result"])


def call(client: TestClient, name: str, **arguments: Any) -> dict[str, Any]:
    return rpc(client, "tools/call", {"name": name, "arguments": arguments})


def test_tools_and_results() -> None:
    with TestClient(create_app(Settings())) as client:
        initialized = rpc(
            client,
            "initialize",
            {
                "protocolVersion": "2025-03-26",
                "capabilities": {},
                "clientInfo": {"name": "test", "version": "1"},
            },
        )
        assert initialized["serverInfo"]["name"] == "sample-mcp"
        tools = {tool["name"]: tool for tool in rpc(client, "tools/list")["tools"]}
        assert set(tools) == {"get_time", "search_notes", "add_note", "delete_note", "fail", "table_demo"}
        for name in ("get_time", "search_notes", "table_demo"):
            assert tools[name]["annotations"]["readOnlyHint"] is True
        assert tools["delete_note"]["annotations"]["destructiveHint"] is True
        assert tools["add_note"].get("annotations") is None
        clock = call(client, "get_time")
        assert datetime.fromisoformat(clock["structuredContent"]["utc"]).utcoffset().total_seconds() == 0
        assert json.loads(clock["content"][0]["text"]) == clock["structuredContent"]
        assert client.get("/healthz").json() == {"status": "ok", "notes": 0}
        note = call(client, "add_note", title="Synthetic Alpha")["structuredContent"]
        assert note["title"] == "Synthetic Alpha"
        assert call(client, "search_notes", query="alpha")["structuredContent"] == {"notes": [note]}
        assert call(client, "search_notes", query="missing")["structuredContent"] == {"notes": []}
        assert client.get("/healthz").json()["notes"] == 1
        table = call(client, "table_demo")["structuredContent"]["ui"]
        assert table["type"] == "table" and table["columns"] and table["rows"]
        assert call(client, "fail")["isError"] is True
        assert call(client, "delete_note", id=note["id"])["structuredContent"]["deleted"] is True
        assert call(client, "delete_note", id=note["id"])["isError"] is True
        assert client.get("/healthz").json()["notes"] == 0


def test_header_auth() -> None:
    with TestClient(create_app(Settings(auth="header", api_key="synthetic-key"))) as client:
        for headers in ({}, {"X-Api-Key": "wrong"}):
            assert client.post("/mcp", headers=headers, json={}).status_code == 401
        assert client.get("/healthz").status_code == 200
        client.headers["X-Api-Key"] = "synthetic-key"
        assert len(rpc(client, "tools/list")["tools"]) == 6


def test_v2_and_instance_isolation() -> None:
    with TestClient(create_app(Settings())) as v1, TestClient(create_app(Settings(toolset="v2"))) as v2:
        first = {t["name"]: t for t in rpc(v1, "tools/list")["tools"]}
        second = {t["name"]: t for t in rpc(v2, "tools/list")["tools"]}
        assert set(second) - set(first) == {"export_notes"}
        assert first["search_notes"]["description"] != second["search_notes"]["description"]
        note = call(v2, "add_note", title="v2 only")["structuredContent"]
        assert call(v2, "export_notes")["structuredContent"] == {"notes": [note]}
        assert v1.get("/healthz").json()["notes"] == 0


def test_sse_optional_and_authenticated() -> None:
    with TestClient(create_app(Settings())) as client:
        assert client.get("/sse").status_code == 404
    app = create_app(Settings(sse=True, auth="header", api_key="synthetic-key"))
    with TestClient(app) as client:
        assert client.get("/sse").status_code == 401
        assert client.post("/messages/?session_id=missing").status_code == 401


def test_sse_sdk_round_trip() -> None:
    app = create_app(Settings(sse=True, auth="header", api_key="synthetic-key"))
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
        server = uvicorn.Server(uvicorn.Config(app, log_level="error", access_log=False))
        worker = threading.Thread(target=server.run, kwargs={"sockets": [listener]}, daemon=True)
        worker.start()
        try:
            deadline = time.monotonic() + 10
            while not server.started and worker.is_alive() and time.monotonic() < deadline:
                time.sleep(0.01)
            assert server.started

            async def exercise() -> None:
                with anyio.fail_after(10):
                    async with (
                        sse_client(
                            f"http://127.0.0.1:{port}/sse",
                            headers={"X-Api-Key": "synthetic-key"},
                        ) as (read, write),
                        ClientSession(read, write) as session,
                    ):
                        await session.initialize()
                        tools = await session.list_tools()
                        assert len(tools.tools) == 6
                        clock = await session.call_tool("get_time", {})
                        assert clock.structured_content is not None
                        assert "utc" in clock.structured_content

            anyio.run(exercise)
        finally:
            server.should_exit = True
            worker.join(timeout=10)
            assert not worker.is_alive()


# `oauth` became a valid mode with M3b.4-1; its own invalid settings are covered in test_oauth.py.
@pytest.mark.parametrize("values", [{"auth": "basic"}, {"auth": "header"}, {"toolset": "v3"}])
def test_invalid_configuration(values: dict[str, str]) -> None:
    with pytest.raises(ValueError):
        Settings(**values)
