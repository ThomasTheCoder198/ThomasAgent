import hashlib
import json
from pathlib import Path
from typing import Any

import httpx
import pytest
from typer.testing import CliRunner

from thomas_ragx import cli

GOOD = b"%PDF-1.4 good"
RAW = {
    "file": "a.pdf",
    "sha256": None,
    "sourceUrl": "https://example.test/a.pdf",
    "license": "public",
    "format": "pdf",
    "lang": "vi",
    "pages": None,
    "fetchedAt": None,
}


@pytest.fixture(autouse=True)
def _env(monkeypatch: pytest.MonkeyPatch) -> Any:
    monkeypatch.setenv("RAG_MINIO_ACCESS_KEY", "a")
    monkeypatch.setenv("RAG_MINIO_SECRET_KEY", "s")
    cli.load_config.cache_clear()
    yield
    cli.load_config.cache_clear()


def _client(monkeypatch: pytest.MonkeyPatch, handler: Any) -> None:
    monkeypatch.setattr(
        cli,
        "golden_http_client",
        lambda _timeout, _user_agent: httpx.AsyncClient(transport=httpx.MockTransport(handler)),
    )


def _manifest(tmp_path: Path, documents: list[dict[str, Any]]) -> Path:
    path = tmp_path / "manifest.json"
    path.write_text(json.dumps({"version": 1, "documents": documents}), encoding="utf-8")
    return path


def _run(command: str, manifest: Path, directory: Path) -> Any:
    option = "--out" if command == "fetch" else "--sources"
    return CliRunner().invoke(
        cli.app, ["eval", "golden", command, "--manifest", str(manifest), option, str(directory)]
    )


def _lines(output: str) -> list[dict[str, Any]]:
    return [json.loads(line) for line in output.splitlines() if line.startswith("{")]


@pytest.mark.asyncio
async def test_golden_client_sends_configured_user_agent(monkeypatch: pytest.MonkeyPatch) -> None:
    seen: list[str] = []

    def handler(request: httpx.Request) -> httpx.Response:
        seen.append(request.headers["User-Agent"])
        return httpx.Response(200)

    original_client = httpx.AsyncClient
    monkeypatch.setattr(
        cli.httpx,
        "AsyncClient",
        lambda **kwargs: original_client(transport=httpx.MockTransport(handler), **kwargs),
    )
    user_agent = "ThomasAgent-golden-fetch/test (contact: https://example.test/project)"
    async with cli.golden_http_client(1.0, user_agent) as client:
        await client.get("https://example.test/a.pdf")
    assert seen == [user_agent]


def test_fetch_pins_the_hash_in_the_manifest_then_verify_passes(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    _client(monkeypatch, lambda r: httpx.Response(200, content=GOOD))
    manifest = _manifest(tmp_path, [RAW])
    sources = tmp_path / "sources"
    result = _run("fetch", manifest, sources)
    assert result.exit_code == 0, result.output
    digest = hashlib.sha256(GOOD).hexdigest()
    saved = json.loads(manifest.read_text(encoding="utf-8"))["documents"][0]
    assert saved["sha256"] == digest and saved["fetchedAt"]
    assert (sources / f"{digest}.pdf").read_bytes() == GOOD
    assert _run("verify", manifest, sources).exit_code == 0


def test_fetch_failure_exits_1_logs_once_and_keeps_the_good_documents(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    def handler(request: httpx.Request) -> httpx.Response:
        return httpx.Response(200, content=GOOD) if request.url.path == "/a.pdf" else httpx.Response(404)

    _client(monkeypatch, handler)
    bad = {**RAW, "file": "b.pdf", "sourceUrl": "https://example.test/b.pdf"}
    manifest = _manifest(tmp_path, [RAW, bad])
    result = _run("fetch", manifest, tmp_path / "sources")
    assert result.exit_code == 1
    failures = [line for line in _lines(result.output) if line.get("msg") == "eval failed"]
    assert len(failures) == 1 and "duration_ms" in failures[0]
    documents = json.loads(manifest.read_text(encoding="utf-8"))["documents"]
    assert documents[0]["sha256"] and documents[1]["sha256"] is None


def test_verify_exits_1_listing_problems(tmp_path: Path) -> None:
    manifest = _manifest(tmp_path, [{**RAW, "sha256": "1" * 64}])
    result = _run("verify", manifest, tmp_path)
    assert result.exit_code == 1
    failure = next(line for line in _lines(result.output) if line.get("msg") == "eval failed")
    assert any("a.pdf" in p and "missing" in p for p in failure["problems"])


def test_a_malformed_manifest_exits_1_without_a_traceback(tmp_path: Path) -> None:
    manifest = _manifest(tmp_path, [{**RAW, "file": "dir/a.pdf"}])
    result = _run("verify", manifest, tmp_path)
    assert result.exit_code == 1 and "Traceback" not in result.output
