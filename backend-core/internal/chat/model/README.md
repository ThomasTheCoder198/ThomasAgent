# Chat model

## Purpose
Defines chat requests, run events, citation metadata (flags and the regenerated answer, `CitationRegenerated`), usage, localized statuses, and public in-stream errors. It does not encode events for the wire (`uistream`) or store anything.

## Entry points
- `Event` — contract emitted by the run service and consumed by the stream encoder.
- `ChatRequest` — input assembled by the chat controller.
- `CitationMarker`, `CitationMarkerWithSpace`, `SourceIDPrefix`, `MetadataNamespace` — how a stored or streamed answer cites its sources; the run, the judge, the widget and the MCP server read answers with these.
- `StatusLabelFor` — a status label with the App or server name filled in (`StatusCallingApp`: "Đang gọi {app}…" / "Calling {app}…"; `StatusMCPUnavailable` and `StatusComposioUnavailable`: "Không kết nối được {server}" / "Could not reach {server}").
- `Status{Label, Key}` — `Label` is the localized text shown verbatim; `Key` is the machine name of the statuses the UI recognises (`mcp_unavailable`, `composio_unavailable`), empty for the rest. The stream encoder sends `{"label", "key"}` (key omitted when empty) and the stored part keeps both.
- `LineKB`, `LineApp`, `LineMCP`, `LineComposio` — the station line of a tool (`LineMCP`: tools of an MCP server; the source is the server's name).
- `Channel` (`ChannelApp`, `ChannelWidget`, `ChannelMCP`) — where a run started; it becomes the `ch` claim of the App token and drives the widget toolset filter.

- `ToolApprovalRequest` and `Finish.Parked` — a call that waits for the owner's approval, and the terminal event of a run that ended parked (the stream shows a plain `finish`). `ParkedRun` is the state stored in `runs.pending_approval` (version 1): the run's own messages ending with the model message that asked, one response slot per tool request (`nil` = the parked `ask` call), the source numbering (`Sources`, `NextSource` = the counter, the next new source is `NextSource+1`), `StepsUsed`, `ChainCostUSD` and `OriginRunID`.

## Dependencies
- Uses: `conversation/model` (roles, channels, triggers, part states), `approval/model`, shared error catalog and UUIDs.
- Used by: chat run service, `internal/chat/uistream`, `eval`, `mcpserver` and `widget`.

## Run & test
```bash
go test ./internal/chat/... -count=1
```

## Conventions
Goldens come from `frontend/scripts/capture-ui-stream-goldens.ts`; regenerate them when `ai` is bumped and fix Go, never the goldens.

## Common failures
- A JSONEq diff on a golden frame → the encoder emits a field the SDK does not, or misses one → fix the encoder or builder, never the golden.
- A 5xx code reaches the client as `INTERNAL_ERROR` → it is not in `publicServerError` → add it there only if it is safe to show and says what to do next. `RUN_TOOL_ABORTED` is there on purpose: an abort-mode App tool failed (R19) and the owner must see why the run ended.

## Continuation (M3a)
`ChatRequest.Continuation{AssistantMessageID, Decisions}` is set instead of `Message` when the browser posts the assistant message back with `approval-responded` tool parts. `ToolApprovalResponse` (the owner's decision, replayed at the start of a continuation; `CallID`, `Line` and `Source` never reach the wire) and `ToolOutputDenied` are the two events a continuation adds.
- `LineComposio` (3b.5-3) labels the stations of Composio meta tools (source "Composio"); `StatusComposioUnavailable` is emitted once when Composio is dropped for a run.
