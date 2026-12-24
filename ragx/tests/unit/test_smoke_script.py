import re
from pathlib import Path

from fastapi.testclient import TestClient

from tests.support import FakeResources
from thomas_ragx.api.app import create_app
from thomas_ragx.platform.config import Config
from thomas_ragx.platform.tracing import RAGX_TRACE_ID_HEADER

SMOKE_SCRIPT = Path(__file__).parents[3] / "scripts" / "smoke.sh"
TRACE_PROBE = re.compile(r'ragx_trace="\$\(curl [^\n]*http://localhost:8090(?P<path>/\S+) ')


def test_the_smoke_trace_probe_asks_a_path_ragx_traces() -> None:
    probe = TRACE_PROBE.search(SMOKE_SCRIPT.read_text(encoding="utf-8"))
    assert probe is not None
    app = create_app(
        Config(minio_access_key="a", minio_secret_key="s", otlp_endpoint=""), resources=FakeResources()
    )
    response = TestClient(app).get(probe["path"])
    assert re.fullmatch("[0-9a-f]{32}", response.headers.get(RAGX_TRACE_ID_HEADER, ""))
