from types import SimpleNamespace
from unittest.mock import AsyncMock

import pytest
from PIL import Image

from tests.unit.parsing.test_parse_service import _service
from tests.unit.test_chat import _handle
from tests.unit.test_figure_describer import cfg
from thomas_ragx.ingest.figure_describer import describe_image_file
from thomas_ragx.parsing.model import BlockType
from thomas_ragx.platform.error_codes_gen import ErrorCode
from thomas_ragx.platform.errors import AppError


async def test_png_without_datalab_gets_a_described_figure_block(tmp_path):
    path = tmp_path / "tiny.png"
    Image.new("RGB", (10, 20)).save(path)
    parsed = await _service(None).parse(path, ".png", external_parsing=False, vision_available=True)
    fake = SimpleNamespace(describe=AsyncMock(return_value="description"))
    result, stats = await describe_image_file(parsed, path, describer=fake, model=_handle(), cfg=cfg())
    assert result.blocks[0].block_type is BlockType.FIGURE
    assert result.blocks[0].text == "description"
    assert result.blocks[0].locator.to_json() == {"kind": "pdf_bbox", "page": 1, "bbox": [0, 0, 10, 20]}
    assert stats.described == 1


async def test_png_with_datalab_ocr_appends_the_description(tmp_path):

    path = tmp_path / "a.png"
    Image.new("RGB", (10, 20)).save(path)
    from tests.unit.parsing.test_parse_service import FakeConverter

    converter = FakeConverter()
    parsed = await _service(converter).parse(path, ".png", external_parsing=True, vision_available=True)
    ocr = "\n".join(block.text for block in parsed.blocks)
    fake = SimpleNamespace(describe=AsyncMock(return_value="description"))
    result, _ = await describe_image_file(parsed, path, describer=fake, model=_handle(), cfg=cfg())
    assert converter.modes
    assert result.blocks[0].text == ocr + "\ndescription"


async def test_png_without_vision_role_and_without_datalab_still_fails_no_text(tmp_path):
    path = tmp_path / "a.png"
    Image.new("RGB", (10, 20)).save(path)
    with pytest.raises(AppError) as exc:
        await _service(None).parse(path, ".png", external_parsing=False)
    assert exc.value.code is ErrorCode.INGEST_NO_TEXT


async def test_image_description_emits_span(tmp_path, monkeypatch):
    from opentelemetry.sdk.trace import TracerProvider
    from opentelemetry.sdk.trace.export import SimpleSpanProcessor
    from opentelemetry.sdk.trace.export.in_memory_span_exporter import InMemorySpanExporter

    from thomas_ragx.ingest import figure_describer

    provider = TracerProvider()
    exporter = InMemorySpanExporter()
    provider.add_span_processor(SimpleSpanProcessor(exporter))
    monkeypatch.setattr(figure_describer.trace, "get_tracer", provider.get_tracer)
    path = tmp_path / "image.png"
    Image.new("RGB", (10, 20)).save(path)
    parsed = await _service(None).parse(path, ".png", external_parsing=False, vision_available=True)
    await describe_image_file(
        parsed,
        path,
        describer=SimpleNamespace(describe=AsyncMock(return_value="description")),
        model=_handle(),
        cfg=cfg(),
    )
    assert [span.name for span in exporter.get_finished_spans()] == ["rag.figure.describe"]
