from pathlib import Path
from typing import Any

import pytest
import yaml

from thomas_ragx.retrieval.tool_catalog import TOOLS, manifest_document

CONTRACT = Path(__file__).resolve().parents[3] / "contracts" / "openapi" / "ragx.v1.yaml"
SCHEMA_NAMES = {
    "attachment_search": "AttachmentSearchInput",
    "kb_search": "KbSearchInput",
    "kb_read_section": "KbReadSectionInput",
    "kb_outline": "KbOutlineInput",
    "kb_list_documents": "KbListDocumentsInput",
}
# Core's embedded fallback reads these schemas from the OpenAPI contract and the model sees the manifest's.
# Keeping them equal keeps the model-visible tool block (and the prompt cache) the same whichever core used.


def _walk(node: Any) -> Any:
    if isinstance(node, dict):
        yield node
        for value in node.values():
            yield from _walk(value)
    elif isinstance(node, list):
        for value in node:
            yield from _walk(value)


@pytest.mark.parametrize("tool", TOOLS, ids=lambda t: t.name)
def test_manifest_input_schema_equals_the_openapi_component(tool: Any) -> None:
    components = yaml.safe_load(CONTRACT.read_text(encoding="utf-8"))["components"]["schemas"]
    manifest = {t["name"]: t for t in manifest_document(timeout_ms=25000, version="0.1.0")["tools"]}
    assert manifest[tool.name]["inputSchema"] == components[SCHEMA_NAMES[tool.name]]


def test_manifest_schemas_are_compact_for_the_model() -> None:
    for tool in manifest_document(timeout_ms=25000, version="0.1.0")["tools"]:
        nodes = list(_walk(tool["inputSchema"]))
        assert not any(k in node for node in nodes for k in ("$defs", "$ref", "title", "default", "anyOf")), (
            tool["name"]
        )
