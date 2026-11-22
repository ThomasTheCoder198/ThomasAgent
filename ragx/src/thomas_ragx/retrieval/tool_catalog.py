from dataclasses import dataclass
from typing import Any, Final

from pydantic import BaseModel

from thomas_ragx.auth.caller import (
    TOOL_ATTACHMENT_SEARCH,
    TOOL_KB_LIST_DOCUMENTS,
    TOOL_KB_OUTLINE,
    TOOL_KB_READ_SECTION,
    TOOL_KB_SEARCH,
)
from thomas_ragx.platform.config import MAX_TOOL_TIMEOUT_MS, MIN_TOOL_TIMEOUT_MS
from thomas_ragx.retrieval.tool_dto import (
    AttachmentSearchInput,
    KbListDocumentsInput,
    KbOutlineInput,
    KbReadSectionInput,
    KbSearchInput,
)

FAILURE_MODE_SKIP: Final = "skip"  # the agent answers without KB evidence rather than aborting (spec §13)
MANIFEST_SCHEMA_VERSION: Final = 1
APP_ID: Final = "ragx"
TOOL_ROUTE_PREFIX: Final = "/tools/"
DEFS_PREFIX: Final = "#/$defs/"
NULLABLE_ANYOF_SIZE: Final = 2  # pydantic writes Optional[X] as anyOf [X, {"type": "null"}]
MIN_TIMEOUT_MS: Final = MIN_TOOL_TIMEOUT_MS  # one source of truth with Config's bounds
MAX_TIMEOUT_MS: Final = MAX_TOOL_TIMEOUT_MS


@dataclass(frozen=True)
class ToolDefinition:
    name: str
    description: str
    input_model: type[BaseModel]
    public: bool = True


# The descriptions are the text the model has always read (core's embedded fallback carries the same words).
# The manifest is their one source from here on: change them here, then in core's fallback in the same change.
TOOLS: Final = (
    ToolDefinition(
        TOOL_KB_SEARCH,
        "Search the agent's knowledge base. Returns numbered sources whose blocks are labelled [n.k]. "
        "Cite a source as [n] or a block as [n.k] right after the claim it supports.",
        KbSearchInput,
    ),
    ToolDefinition(
        TOOL_KB_READ_SECTION,
        "Read one whole section by its nodeId (from kb_search or kb_outline) "
        "when a passage needs more context.",
        KbReadSectionInput,
    ),
    ToolDefinition(
        TOOL_KB_OUTLINE, "List the section outline of one document by its fileId.", KbOutlineInput
    ),
    ToolDefinition(
        TOOL_KB_LIST_DOCUMENTS,
        "List the documents in the knowledge base, optionally filtered by name or type.",
        KbListDocumentsInput,
    ),
    ToolDefinition(
        TOOL_ATTACHMENT_SEARCH,
        "Search the conversation attachments. Returns numbered sources with labelled blocks.",
        AttachmentSearchInput,
        public=False,
    ),
)
TOOL_NAMES: Final = tuple(tool.name for tool in TOOLS)


def _inline_refs(node: Any, defs: dict[str, Any]) -> Any:
    if isinstance(node, list):
        return [_inline_refs(item, defs) for item in node]
    if not isinstance(node, dict):
        return node
    ref = node.get("$ref")
    if isinstance(ref, str) and ref.startswith(DEFS_PREFIX):
        return _inline_refs(defs[ref.removeprefix(DEFS_PREFIX)], defs)
    return {key: _inline_refs(value, defs) for key, value in node.items()}


def _is_null(schema: Any) -> bool:
    return isinstance(schema, dict) and schema == {"type": "null"}


def _compact(node: Any) -> Any:
    """Drop titles, `default: null` and `anyOf [X, null]` (an optional property); the model needs none."""
    if isinstance(node, list):
        return [_compact(item) for item in node]
    if not isinstance(node, dict):
        return node
    out: dict[str, Any] = {}
    for key, value in node.items():
        if key == "properties":  # a property may be called "title"; only schema keywords are dropped
            out[key] = {name: _compact(sub) for name, sub in value.items()}
        elif key == "title" or (key == "default" and value is None):
            continue
        else:
            out[key] = _compact(value)
    options = out.get("anyOf")
    if isinstance(options, list) and len(options) == NULLABLE_ANYOF_SIZE and any(map(_is_null, options)):
        (present,) = (o for o in options if not _is_null(o))
        del out["anyOf"]
        out = {**present, **out}
    return out


def compact_input_schema(model: type[BaseModel]) -> dict[str, Any]:
    """The input schema in the compact form the model reads and ragx.v1.yaml documents: refs inlined."""
    schema = model.model_json_schema(by_alias=True)
    defs = schema.pop("$defs", {})
    compacted: dict[str, Any] = _compact(_inline_refs(schema, defs))
    return compacted


def manifest_document(timeout_ms: int, version: str) -> dict[str, Any]:
    if not MIN_TIMEOUT_MS <= timeout_ms <= MAX_TIMEOUT_MS:
        raise ValueError(f"manifest timeout must be between {MIN_TIMEOUT_MS} and {MAX_TIMEOUT_MS} ms")
    return {
        "schemaVersion": MANIFEST_SCHEMA_VERSION,
        "id": APP_ID,
        "name": APP_ID,
        "version": version,
        "tools": [
            {
                "name": tool.name,
                "description": tool.description,
                "route": TOOL_ROUTE_PREFIX + tool.name,
                "inputSchema": compact_input_schema(tool.input_model),
                "timeoutMs": timeout_ms,
                "failureMode": FAILURE_MODE_SKIP,
                "readOnly": True,
                "idempotent": True,
                "public": tool.public,
            }
            for tool in TOOLS
        ],
    }
