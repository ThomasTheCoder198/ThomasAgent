from pathlib import Path
from unittest.mock import AsyncMock

import pytest

from thomas_ragx.attachments.extract import extract_document, render_markdown
from thomas_ragx.parsing.model import (
    Block,
    BlockType,
    ParsedDocument,
    ParseProvider,
    pdf_bbox,
    sheet_range,
    text_lines,
)


def test_markdown_carries_page_markers():
    doc = ParsedDocument(
        tuple(Block(str(i), BlockType.TEXT, f"Page {i}", pdf_bbox(i, None)) for i in range(1, 4)),
        ParseProvider.LOCAL,
        3,
    )
    text = render_markdown(doc)
    assert text.index("[trang 1]") < text.index("[trang 2]") < text.index("[trang 3]")
    sheet = ParsedDocument(
        (Block("b", BlockType.TEXT, "cell", sheet_range("Sheet1", "A1")),), ParseProvider.LOCAL
    )
    assert "[sheet Sheet1]" in render_markdown(sheet)


@pytest.mark.asyncio
async def test_mode_by_token_estimate():
    parser = AsyncMock()
    for chars, mode in [(80000, "inline"), (80001, "indexed")]:
        parser.parse.return_value = ParsedDocument(
            (Block("b", BlockType.TEXT, "x" * chars, text_lines(1, 1)),), ParseProvider.LOCAL, 1
        )
        result = await extract_document(
            parser,
            Path("fake.pdf"),
            ".pdf",
            external_parsing=False,
            chars_per_token=4,
            inline_max_tokens=20000,
        )
        assert result.mode == mode
    parser.reset_mock()
    result = await extract_document(
        parser, Path("fake.png"), ".png", external_parsing=False, chars_per_token=4, inline_max_tokens=20000
    )
    assert result.mode == "image"
    parser.parse.assert_not_called()


@pytest.mark.asyncio
async def test_token_estimate_includes_markers():
    parser = AsyncMock()
    parser.parse.return_value = ParsedDocument(
        (Block("b", BlockType.TEXT, "abcd", pdf_bbox(1, None)),), ParseProvider.LOCAL, 1
    )
    result = await extract_document(
        parser, Path("fake.pdf"), ".pdf", external_parsing=False, chars_per_token=4, inline_max_tokens=20000
    )
    assert result.token_estimate == (len(result.markdown) + 3) // 4
    assert result.token_estimate > 1


def test_attachment_defaults_match_shared_contract():
    import json

    from thomas_ragx.kb.upload import SUPPORTED_EXTENSIONS
    from thomas_ragx.platform.config import Config

    contract = json.loads(
        (Path(__file__).resolve().parents[3] / "contracts/chat-attachment.json").read_text(encoding="utf-8")
    )
    config = Config(minio_access_key="a", minio_secret_key="s")
    assert config.attachment_max_bytes == contract["maxFileBytes"]
    assert config.attachment_inline_max_tokens == contract["inlineMaxTokens"]
    assert config.attachment_chars_per_token == contract["charsPerToken"]
    assert set(SUPPORTED_EXTENSIONS) == set(contract["extensions"])


@pytest.mark.asyncio
async def test_text_layer_pdf_attachment_parses_locally(tmp_path, monkeypatch):
    import pymupdf
    from opentelemetry.sdk.trace import TracerProvider

    from thomas_ragx.attachments import factory
    from thomas_ragx.platform.config import Config

    converter = AsyncMock()
    monkeypatch.setattr(factory, "create_converter", lambda config: converter)
    config = Config(
        minio_access_key="a",
        minio_secret_key="s",
        pdf_local_first_enabled=False,
        pdf_local_min_chars_per_page=30,
    )
    path = tmp_path / "text.pdf"
    with pymupdf.open() as doc:
        page = doc.new_page()
        page.insert_text(
            (72, 72), "This is a text layer attachment with enough readable words to route locally."
        )
        doc.save(str(path))
    parser = factory.create_parser(config, TracerProvider().get_tracer(__name__))
    parsed = await parser.parse(path, ".pdf", external_parsing=True)
    assert "text layer attachment" in " ".join(block.text for block in parsed.blocks)
    converter.convert.assert_not_called()
