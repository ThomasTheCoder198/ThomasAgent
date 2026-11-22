import json
from pathlib import Path
from typing import Any

import jsonschema
import pytest

from thomas_ragx.retrieval.tool_catalog import manifest_document

REPO = Path(__file__).resolve().parents[3]
SCHEMA = json.loads((REPO / "contracts" / "app-manifest.schema.json").read_text(encoding="utf-8"))
SCOPE_KEYS = {"kb_id", "tenant_id", "org_id"}
OBJECT_KEYWORDS = ("properties", "patternProperties", "$defs", "definitions")
LIST_KEYWORDS = ("anyOf", "oneOf", "allOf", "prefixItems")
SINGLE_KEYWORDS = ("items", "not", "if", "then", "else", "contains", "additionalProperties")


def _walk(schema: Any, path: str, problems: list[str]) -> None:  # noqa: C901 -- walk every contract keyword
    if not isinstance(schema, dict):
        return
    is_object = (
        schema.get("type") == "object"
        or (isinstance(schema.get("type"), list) and "object" in schema["type"])
        or ("properties" in schema and "type" not in schema)
    )
    if is_object and schema.get("additionalProperties") is not False:
        problems.append(f"{path}: not closed")
    ref = schema.get("$ref")
    if isinstance(ref, str) and not ref.startswith("#/$defs/"):
        problems.append(f"{path}: remote ref")
    for name in schema.get("properties", {}):
        if name in SCOPE_KEYS:
            problems.append(f"{path}/properties/{name}: scope key")
    for keyword in OBJECT_KEYWORDS:
        for key, sub in schema.get(keyword, {}).items():
            _walk(sub, f"{path}/{keyword}/{key}", problems)
    for keyword in LIST_KEYWORDS:
        for index, sub in enumerate(schema.get(keyword, [])):
            _walk(sub, f"{path}/{keyword}/{index}", problems)
    for keyword in SINGLE_KEYWORDS:
        _walk(schema.get(keyword), f"{path}/{keyword}", problems)


def test_manifest_matches_app_contract() -> None:
    document = manifest_document(timeout_ms=25000, version="0.1.0")
    jsonschema.validate(document, SCHEMA)
    problems: list[str] = []
    for index, tool in enumerate(document["tools"]):
        _walk(tool["inputSchema"], f"tools/{index}/inputSchema", problems)
    assert problems == []


def test_manifest_tools_are_read_only_skip_in_core_order_with_private_attachment_search() -> None:
    document = manifest_document(timeout_ms=25000, version="0.1.0")
    assert document["id"] == "ragx"
    assert "service" not in document
    assert [tool["name"] for tool in document["tools"]] == [
        "kb_search",
        "kb_read_section",
        "kb_outline",
        "kb_list_documents",
        "attachment_search",
    ]
    for tool in document["tools"]:
        assert tool["route"] == f"/tools/{tool['name']}"
        assert tool["readOnly"] is True
        assert tool["idempotent"] is True
        assert tool["public"] is (tool["name"] != "attachment_search")
        assert tool["failureMode"] == "skip"
        assert tool["timeoutMs"] == 25000


@pytest.mark.parametrize("timeout_ms", [99, 30001])
def test_manifest_timeout_must_fit_contract(timeout_ms: int) -> None:
    with pytest.raises(ValueError):
        manifest_document(timeout_ms=timeout_ms, version="0.1.0")


@pytest.mark.parametrize("timeout_ms", [100, 30000])
def test_manifest_timeout_accepts_contract_bounds(timeout_ms: int) -> None:
    document = manifest_document(timeout_ms=timeout_ms, version="0.1.0")
    jsonschema.validate(document, SCHEMA)
    assert all(tool["timeoutMs"] == timeout_ms for tool in document["tools"])
