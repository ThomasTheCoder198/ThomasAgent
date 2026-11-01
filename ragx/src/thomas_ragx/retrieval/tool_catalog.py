from dataclasses import dataclass
from typing import Any, Final

from pydantic import BaseModel

from thomas_ragx.auth.caller import (
    TOOL_KB_LIST_DOCUMENTS,
    TOOL_KB_OUTLINE,
    TOOL_KB_READ_SECTION,
    TOOL_KB_SEARCH,
)
from thomas_ragx.platform.config import MAX_TOOL_TIMEOUT_MS, MIN_TOOL_TIMEOUT_MS
from thomas_ragx.retrieval.tool_dto import (
    KbListDocumentsInput,
    KbOutlineInput,
    KbReadSectionInput,
    KbSearchInput,
)

FAILURE_MODE_SKIP: Final = "skip"  # the agent answers without KB evidence rather than aborting (spec §13)
MANIFEST_SCHEMA_VERSION: Final = 1
APP_ID: Final = "ragx"
TOOL_ROUTE_PREFIX: Final = "/tools/"
MIN_TIMEOUT_MS: Final = MIN_TOOL_TIMEOUT_MS  # one source of truth with Config's bounds
MAX_TIMEOUT_MS: Final = MAX_TOOL_TIMEOUT_MS


@dataclass(frozen=True)
class ToolDefinition:
    name: str
    description: str
    input_model: type[BaseModel]


TOOLS: Final = (
    ToolDefinition(
        TOOL_KB_SEARCH,
        "Search the Agent's Knowledge Base. Returns passages split into labelled blocks "
        "([n.k]) with locators; cite the labels you use.",
        KbSearchInput,
    ),
    ToolDefinition(
        TOOL_KB_READ_SECTION,
        "Read one section (and its subsections) of a document in full.",
        KbReadSectionInput,
    ),
    ToolDefinition(
        TOOL_KB_OUTLINE, "List the section tree of one document (titles and short summaries).", KbOutlineInput
    ),
    ToolDefinition(
        TOOL_KB_LIST_DOCUMENTS,
        "List the documents in the Knowledge Base, optionally filtered by name or type.",
        KbListDocumentsInput,
    ),
)
TOOL_NAMES: Final = tuple(tool.name for tool in TOOLS)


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
                "inputSchema": tool.input_model.model_json_schema(by_alias=True),
                "timeoutMs": timeout_ms,
                "failureMode": FAILURE_MODE_SKIP,
                "readOnly": True,
                "idempotent": True,
                "public": True,
            }
            for tool in TOOLS
        ],
    }
