import pytest
import structlog.testing
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import SimpleSpanProcessor
from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

from tests.unit.parsing.test_parse_service import FakeConverter
from tests.unit.parsing.test_pdf_router import _one_page_pdf_without_text, _text_pdf
from thomas_ragx.parsing.model import ParseProvider
from thomas_ragx.parsing.pdf_router import PdfRoute
from thomas_ragx.parsing.registry import local_registry
from thomas_ragx.parsing.service import ParseService


def _service(converter, pdf_route, provider=None):
    return ParseService(
        local_registry(),
        converter,
        mode="balanced",
        retry_mode="accurate",
        min_quality=3.0,
        local_first_extensions=(".docx", ".pptx"),
        tracer=(provider or TracerProvider()).get_tracer(__name__),
        pdf_route=pdf_route,
    )


async def test_parse_service_parses_a_dense_pdf_locally_and_never_calls_datalab(tmp_path):
    converter = FakeConverter()
    exporter = InMemorySpanExporter()
    provider = TracerProvider()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    with structlog.testing.capture_logs() as logs:
        parsed = await _service(converter, lambda p: PdfRoute.LOCAL, provider).parse(
            _text_pdf(tmp_path), ".PDF", external_parsing=True, span_attributes={"request_id": "r-test"}
        )
    assert not converter.modes and parsed.blocks and parsed.degraded is False
    assert parsed.provider is ParseProvider.LOCAL
    local = next(s for s in exporter.get_finished_spans() if s.name == "rag.parse.local")
    assert local.attributes["parse.route"] == "local"
    assert local.attributes["request_id"] == "r-test"
    entry = next(e for e in logs if e["event"] == "pdf routed local")
    assert entry["page_count"] == 2 and entry["duration_ms"] >= 0


async def test_parse_service_sends_a_scan_to_datalab_as_today(tmp_path):
    converter = FakeConverter()
    parsed = await _service(converter, lambda p: PdfRoute.DATALAB).parse(
        _one_page_pdf_without_text(tmp_path), ".pdf", external_parsing=True
    )
    assert len(converter.modes) == 1 and parsed.provider is ParseProvider.DATALAB


async def test_a_local_pdf_with_no_blocks_is_rescued_by_datalab(tmp_path):
    converter = FakeConverter()
    parsed = await _service(converter, lambda p: PdfRoute.LOCAL).parse(
        _one_page_pdf_without_text(tmp_path), ".pdf", external_parsing=True
    )
    assert len(converter.modes) == 1 and parsed.blocks and not parsed.degraded


async def test_disabled_route_keeps_todays_datalab_first_behaviour(tmp_path):
    converter = FakeConverter()
    await _service(converter, None).parse(_text_pdf(tmp_path), ".pdf", external_parsing=True)
    assert len(converter.modes) == 1


@pytest.mark.parametrize("route", [None, PdfRoute.LOCAL, PdfRoute.DATALAB])
async def test_org_with_external_parsing_off_never_calls_datalab_either_way(tmp_path, route):
    converter = FakeConverter()
    pdf_route = (lambda p: route) if route else None
    await _service(converter, pdf_route).parse(_text_pdf(tmp_path), ".pdf", external_parsing=False)
    assert not converter.modes


async def test_non_pdf_does_not_invoke_router(tmp_path):
    path = tmp_path / "a.txt"
    path.write_text("Synthetic text", encoding="utf-8")

    def unexpected(path):
        pytest.fail("PDF router invoked for text")

    parsed = await _service(FakeConverter(), unexpected).parse(path, ".txt", external_parsing=True)
    assert parsed.blocks
