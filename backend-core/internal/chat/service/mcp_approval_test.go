package service_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const addNoteInput = `{"text":"Mua sữa"}`

// askNoteTool is an `ask` MCP tool that takes a text, like the sample server's add_note.
func askNoteTool() appmodel.OfferedExternalTool {
	tool := offeredExternalFixture()
	tool.Name, tool.ModelName, tool.Policy = "add_note", "mcp_sample_add_note", appmodel.PolicyAsk
	tool.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"text":{"type":"string"}}}`)
	return tool
}

func okExternal() *fakeExternal {
	return &fakeExternal{result: mcpx.CallResult{ModelText: "<tool_output>\nsaved\n</tool_output>", UIOutput: json.RawMessage(`{"id":"n1"}`)}}
}

func TestRun_AskMCPToolParksWithoutCalling(t *testing.T) {
	tool := askNoteTool()
	ext := okExternal()
	h := externalHarness(t, tool, ext)
	h.server.Push(toolCalls(genkitxtest.ToolCall{ID: "call_1", Name: "mcp_sample_add_note", Arguments: addNoteInput}))

	terminal, err := h.execute(t, tenantContext(), "thêm ghi chú")

	require.NoError(t, err)
	require.Equal(t, chatmodel.Finish{Parked: true}, terminal)
	require.Zero(t, ext.callCount(), "an ask tool never runs before approval")
	parked := h.store.parked(t)
	require.Len(t, parked.Approvals, 1)
	approval := parked.Approvals[0]
	require.Equal(t, "mcp_sample_add_note", approval.ToolName)
	require.NotNil(t, approval.ToolID)
	require.Equal(t, tool.ToolID, *approval.ToolID, "the approval names the MCP tool row, for always-allow")
	events := h.eventsFor(t)
	require.Equal(t, []string{"tool-input-available", "tool-approval-request"}, events.typesFor("call_1"))
	input := eventsOf[chatmodel.ToolInputAvailable](h.sink.all())[0]
	require.Equal(t, chatmodel.LineMCP, input.Line)
	require.Equal(t, "Sample", input.Source)
	require.Empty(t, h.audit.events, "R20 audits a call when its approval closes")
}

func TestResume_ApprovedMCPCallRunsWithTheParkedInput(t *testing.T) {
	ext := okExternal()
	h := externalHarness(t, askNoteTool(), ext)
	h.parkedState(t, parkedWith(toolReq("call_1", "mcp_sample_add_note", addNoteInput)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.server.Push(genkitxtest.Turn{Text: "Đã thêm."})

	terminal, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, chatmodel.Finish{}, terminal)
	require.Equal(t, 1, ext.callers, "the continuation opens its own run caller")
	require.Equal(t, 1, ext.callCount())
	require.JSONEq(t, addNoteInput, string(ext.inputs[0]))
	require.Equal(t, 1, ext.closes)
	response := eventsOf[chatmodel.ToolApprovalResponse](h.sink.all())[0]
	require.Equal(t, chatmodel.ToolApprovalResponse{CallID: "call_1", ApprovalID: "appr_1", Approved: true, Line: chatmodel.LineMCP, Source: "Sample"}, response)
	row := h.audit.forCall(t, "call_1").Metadata
	require.Equal(t, "success", row["status"])
	require.Equal(t, "mcp", row["source"])
	require.Equal(t, "add_note", row["tool"])
	require.Equal(t, "appr_1", row["approvalId"])
	require.Equal(t, testUserID.String(), row["approverUserId"])
	require.Equal(t, "sample", row["serverSlug"])
}

func TestResume_DeniedMCPCallNeverRunsAndIsAuditedAsMCP(t *testing.T) {
	ext := okExternal()
	h := externalHarness(t, askNoteTool(), ext)
	h.parkedState(t, parkedWith(toolReq("call_1", "mcp_sample_add_note", addNoteInput)))
	h.decisions(dec("appr_1", "call_1", false, false))
	h.server.Push(genkitxtest.Turn{Text: "Bạn đã từ chối."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Zero(t, ext.callCount())
	row := h.audit.forCall(t, "call_1").Metadata
	require.Equal(t, "denied", row["status"])
	require.Equal(t, "mcp", row["source"])
	require.Equal(t, "sample", row["serverSlug"])
}

func TestResume_MCPToolTurnedNeedsReviewBetweenParkAndApproveIsRejected(t *testing.T) {
	ext := okExternal()
	h := externalHarness(t, askNoteTool(), ext)
	h.deps.ExternalTools = &fakeExternalTools{} // needs_review and off tools are not offered any more
	h.parkedState(t, parkedWith(toolReq("call_1", "mcp_sample_add_note", addNoteInput)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.server.Push(genkitxtest.Turn{Text: "Không thực hiện được."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Zero(t, ext.callCount())
	require.Equal(t, "rejected", h.audit.forCall(t, "call_1").Metadata["status"])
	require.Equal(t, "TOOL_APPROVAL_CLOSED", h.audit.forCall(t, "call_1").Metadata["errorCode"])
}

func TestResume_ApprovedMCPInputThatNoLongerPassesTheSchemaIsRejected(t *testing.T) {
	ext := okExternal()
	tool := askNoteTool()
	tool.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"required":["body"],"properties":{"body":{"type":"string"}}}`)
	h := externalHarness(t, tool, ext)
	h.parkedState(t, parkedWith(toolReq("call_1", "mcp_sample_add_note", addNoteInput)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.server.Push(genkitxtest.Turn{Text: "Không thực hiện được."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Zero(t, ext.callCount())
	row := h.audit.forCall(t, "call_1").Metadata
	require.Equal(t, "rejected", row["status"])
	require.Equal(t, "mcp", row["source"])
}

func TestRun_MixedBatchOfAutoMCPAndAskMCPParksOnlyTheAsk(t *testing.T) {
	ask, auto := askNoteTool(), offeredExternalFixture()
	ext := okExternal()
	h := newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: []appmodel.OfferedExternalTool{ask, auto}}
		h.deps.ExternalCalls = ext
	})
	h.server.Push(toolCalls(
		genkitxtest.ToolCall{ID: "c1", Name: "mcp_sample_get_time", Arguments: `{}`},
		genkitxtest.ToolCall{ID: "c2", Name: "mcp_sample_add_note", Arguments: addNoteInput},
	))

	terminal, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Equal(t, chatmodel.Finish{Parked: true}, terminal)
	require.Equal(t, 1, ext.callCount(), "only the auto tool ran")
	require.Equal(t, "get_time", ext.calls[0].Name)
	parked := h.store.parked(t)
	require.Len(t, parked.Approvals, 1)
	require.Equal(t, "c2", parked.Approvals[0].ToolCallID)
	var state chatmodel.ParkedRun
	require.NoError(t, json.Unmarshal(parked.State, &state))
	require.NotNil(t, state.PartialResponses[0])
	require.Nil(t, state.PartialResponses[1])
}

func TestRun_AskMCPToolOfADownServerIsNotParked(t *testing.T) {
	auto, ask := offeredExternalFixture(), askNoteTool()
	ask.ServerID = auto.ServerID // one server, two tools
	ext := &fakeExternal{errByServer: map[uuid.UUID]error{auto.ServerID: errors.ErrMCPUnavailable}}
	h := newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: []appmodel.OfferedExternalTool{ask, auto}}
		h.deps.ExternalCalls = ext
	})
	h.server.Push(
		toolCalls(genkitxtest.ToolCall{ID: "c1", Name: "mcp_sample_get_time", Arguments: `{}`}),
		toolCalls(genkitxtest.ToolCall{ID: "c2", Name: "mcp_sample_add_note", Arguments: addNoteInput}),
		genkitxtest.Turn{Text: "Máy chủ không dùng được."},
	)

	terminal, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Equal(t, chatmodel.Finish{}, terminal, "a dropped server's ask tool is answered, not parked")
	require.Zero(t, h.store.parkCount())
	require.Contains(t, h.toolResponseText(t, 2, "c2"), "MCP_UNAVAILABLE")
}
