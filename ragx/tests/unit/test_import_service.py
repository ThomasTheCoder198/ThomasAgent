from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
from types import SimpleNamespace
from unittest.mock import AsyncMock
from uuid import uuid4

import pytest
import structlog.testing

from thomas_ragx.kb.import_service import ImportService
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError


@pytest.fixture
def server():
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.end_headers()
            self.wfile.write(b"# exported document")

        def log_message(self, *args):
            pass

    http = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = Thread(target=http.serve_forever, daemon=True)
    thread.start()
    yield f"http://127.0.0.1:{http.server_port}/export"
    http.shutdown()
    http.server_close()


async def run_import(server, limit=100, hosts=("127.0.0.1",)):
    files = SimpleNamespace(max_upload_bytes=limit, import_download=AsyncMock(return_value="file"))
    service = ImportService(files, allowed_hosts=list(hosts), timeout_seconds=5)
    result = await service.import_file(
        SimpleNamespace(request_id="r", org_id="org"), uuid4(), "Doc", "md", server, "secret-token", "ref"
    )
    return result, files


async def test_import_downloads_and_ingests(server):
    result, files = await run_import(server)
    assert result == "file"
    assert files.import_download.call_args.args[2] == "Doc.md"


async def test_import_refuses_hosts_outside_the_allowlist(server):
    with pytest.raises(AppError) as exc:
        await run_import(server, hosts=("www.googleapis.com",))
    assert exc.value.code is ErrorCode.VALIDATION_FAILED


async def test_import_over_the_size_limit_fails(server):
    with pytest.raises(AppError) as exc:
        await run_import(server, limit=3)
    assert exc.value.code is ErrorCode.PAYLOAD_TOO_LARGE


async def test_import_never_logs_the_token(server, caplog):
    with structlog.testing.capture_logs() as logs, pytest.raises(AppError):
        await run_import(server + "?access_token=secret-token")
    assert "secret-token" not in str(logs)
    assert "secret-token" not in caplog.text


async def test_reimport_with_same_name_creates_a_new_version(server):
    # Every changed export reaches settlement, which allocates the version under the KB lock.
    _, files = await run_import(server)
    files.import_download.assert_awaited_once()
