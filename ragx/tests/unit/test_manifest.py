from thomas_ragx.retrieval.tool_catalog import TOOL_NAMES, manifest_document


def test_manifest_lists_the_four_tools_with_closed_schemas() -> None:
    tools = manifest_document(timeout_ms=20000, version="0.1.0")["tools"]
    assert (
        [t["name"] for t in tools]
        == list(TOOL_NAMES)
        == [
            "kb_search",
            "kb_read_section",
            "kb_outline",
            "kb_list_documents",
        ]
    )
    for tool in tools:
        assert tool["inputSchema"]["additionalProperties"] is False
        assert (tool["timeoutMs"], tool["failureMode"], tool["public"]) == (20000, "skip", True)
        assert "kbId" not in tool["inputSchema"]["properties"]
    assert tools[0]["inputSchema"]["required"] == ["query"]
