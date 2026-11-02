package service_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const (
	searchInput  = `{"queries":[{"use_case":"get my GitHub profile"}]}`
	composioName = "Composio"
)

var composioSourceID = uuid.New()

// composioTool is a Composio meta tool as the offer query returns it: no server row (the source id stands in for the
// server id), the verbatim name, and the org's toolkits for the audit row.
func composioTool(name string, policy appmodel.Policy) appmodel.OfferedExternalTool {
	return appmodel.OfferedExternalTool{ToolID: uuid.New(), SourceID: composioSourceID, ServerID: composioSourceID, Kind: appmodel.SourceKindComposio,
		ServerSlug: "composio", ServerName: composioName, Name: name, ModelName: name, Description: name + " description",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":true}`), Policy: policy, Toolkits: []string{"github", "gmail"}}
}

func composioHarness(t *testing.T, ext *fakeExternal, tools ...appmodel.OfferedExternalTool) *harness {
	t.Helper()
	return newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: tools}
		h.deps.ExternalCalls = ext
	})
}

func okSearch() *fakeExternal {
	return &fakeExternal{result: mcpx.CallResult{ModelText: "<tool_output>\nGITHUB_GET_THE_AUTHENTICATED_USER\n</tool_output>", UIOutput: json.RawMessage(`{"ok":true}`)}}
}

func TestBuildToolset_ComposioToolsComeAfterMCPAndKeepTheirNames(t *testing.T) {
	mcp := offeredExternalFixture()
	external := []appmodel.OfferedExternalTool{
		composioTool("COMPOSIO_SEARCH_TOOLS", appmodel.PolicyAuto),
		composioTool("COMPOSIO_MULTI_EXECUTE_TOOL", appmodel.PolicyAsk),
		composioTool("COMPOSIO_REMOTE_BASH_TOOL", appmodel.PolicyOff),
		mcp,
	}

	ts, stats, err := service.BuildToolset(kbDefs(t), nil, external, model.ChannelApp, 40)

	require.NoError(t, err)
	require.Equal(t, []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents", "mcp_sample_get_time",
		"COMPOSIO_MULTI_EXECUTE_TOOL", "COMPOSIO_SEARCH_TOOLS"}, names(ts), "KB, then MCP, then Composio by name; off tools are not offered (OD-2)")
	require.Equal(t, 7, stats.Offered)
	tool, ok := ts.Lookup("COMPOSIO_SEARCH_TOOLS")
	require.True(t, ok)
	require.Equal(t, service.ToolKindComposio, tool.Kind)
	require.NotNil(t, tool.Schema, "the stored schema is compiled for input validation")
	key, source := ts.StatusFor("COMPOSIO_SEARCH_TOOLS")
	require.Equal(t, model.StatusCallingApp, key)
	require.Equal(t, composioName, source)
}

func TestBuildToolset_TheWidgetNeverGetsComposioTools(t *testing.T) {
	ts, _, err := service.BuildToolset(kbDefs(t), nil, []appmodel.OfferedExternalTool{composioTool("COMPOSIO_SEARCH_TOOLS", appmodel.PolicyAuto)},
		model.ChannelWidget, 40)

	require.NoError(t, err)
	_, found := ts.Lookup("COMPOSIO_SEARCH_TOOLS")
	require.False(t, found, "no widget channel before M7 (R14)")
}

func TestRun_CallsComposioSearchWrapsOutputAndAuditsAsComposio(t *testing.T) {
	ext := okSearch()
	tool := composioTool("COMPOSIO_SEARCH_TOOLS", appmodel.PolicyAuto)
	h := composioHarness(t, ext, tool)
	h.scriptCall("call_1", "COMPOSIO_SEARCH_TOOLS", searchInput, "Dùng GITHUB_GET_THE_AUTHENTICATED_USER.")

	terminal, err := h.execute(t, tenantContext(), "Tìm công cụ để lấy hồ sơ GitHub của tôi.")

	require.NoError(t, err)
	require.IsType(t, model.Finish{}, terminal)
	require.Equal(t, 1, ext.callCount())
	require.Equal(t, appmodel.SourceKindComposio, ext.calls[0].Kind)
	require.Equal(t, "COMPOSIO_SEARCH_TOOLS", ext.calls[0].Name)
	text := h.toolResponseText(t, 1, "call_1")
	require.Contains(t, text, `<tool_output name="COMPOSIO_SEARCH_TOOLS">`)
	require.Contains(t, text, "GITHUB_GET_THE_AUTHENTICATED_USER")
	events := h.eventsFor(t)
	input := events.toolInput("call_1")
	require.Equal(t, model.LineComposio, input.Line)
	require.Equal(t, composioName, input.Source)
	require.JSONEq(t, `{"ok":true}`, string(events.toolOutput("call_1").Output))

	a := h.audit.only(t)
	require.Equal(t, "COMPOSIO_SEARCH_TOOLS", a.TargetID)
	require.Equal(t, "success", a.Metadata["status"])
	require.Equal(t, "composio", a.Metadata["source"])
	require.Equal(t, []string{"github", "gmail"}, a.Metadata["toolkits"])
	require.Equal(t, "COMPOSIO_SEARCH_TOOLS", a.Metadata["tool"])
	require.NotContains(t, a.Metadata, "serverId", "Composio has no server row")
	require.NotContains(t, a.Metadata, "appId")
	require.Len(t, a.Metadata["inputSha256"], 64)
	require.Equal(t, 1, ext.closes)
}

func TestRun_ComposioInputIsCheckedAgainstTheStoredSchema(t *testing.T) {
	ext := okSearch()
	tool := composioTool("COMPOSIO_SEARCH_TOOLS", appmodel.PolicyAuto)
	tool.InputSchema = json.RawMessage(`{"type":"object","required":["queries"],"properties":{"queries":{"type":"array"}}}`)
	h := composioHarness(t, ext, tool)
	h.scriptCall("call_1", "COMPOSIO_SEARCH_TOOLS", `{"wrong":1}`, "ok")

	_, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Zero(t, ext.callCount(), "an invalid input never reaches Composio")
	require.Equal(t, "rejected", h.audit.only(t).Metadata["status"])
	require.Equal(t, "composio", h.audit.only(t).Metadata["source"])
}

func TestRun_UnavailableComposioIsDroppedAnnouncedOnceAndHinted(t *testing.T) {
	for _, cause := range []error{errors.ErrComposioUnavailable, errors.ErrComposioRejected} {
		t.Run(string(errors.CodeOf(cause)), func(t *testing.T) {
			ext := okSearch()
			ext.err = cause
			h := composioHarness(t, ext, composioTool("COMPOSIO_SEARCH_TOOLS", appmodel.PolicyAuto), composioTool("COMPOSIO_GET_TOOL_SCHEMAS", appmodel.PolicyAuto))
			h.server.Push(
				toolCalls(
					genkitxtest.ToolCall{ID: "c1", Name: "COMPOSIO_SEARCH_TOOLS", Arguments: searchInput},
					genkitxtest.ToolCall{ID: "c2", Name: "COMPOSIO_GET_TOOL_SCHEMAS", Arguments: `{}`}),
				toolCalls(genkitxtest.ToolCall{ID: "c3", Name: "COMPOSIO_SEARCH_TOOLS", Arguments: searchInput}),
				genkitxtest.Turn{Text: "Composio không dùng được."},
			)

			events := h.runAll(t, "x")

			require.Equal(t, 1, countLabel(statusLabels(events), "composio_unavailable"), "one status line, however many calls fail")
			for _, status := range eventsOf[model.Status](events) {
				if status.Key == model.StatusComposioUnavailable {
					require.Contains(t, status.Label, composioName)
				}
			}
			require.Zero(t, countLabel(statusLabels(events), "mcp_unavailable"))
			require.Equal(t, string(errors.CodeOf(cause)), h.eventsFor(t).toolError("c3").ErrorText)
			require.NotContains(t, h.offeredToolNames(1), "COMPOSIO_SEARCH_TOOLS", "the dropped source leaves the tool block")
			require.Contains(t, h.toolResponseText(t, 1, "c1"), "Composio", "the model is told what the failure means")
		})
	}
}

func TestRun_AComposioToolFailureLeavesTheSourceInTheRun(t *testing.T) {
	ext := &fakeExternal{result: mcpx.CallResult{IsError: true}, err: errors.ErrMCPToolFailed}
	h := composioHarness(t, ext, composioTool("COMPOSIO_SEARCH_TOOLS", appmodel.PolicyAuto))
	h.server.Push(
		toolCalls(genkitxtest.ToolCall{ID: "c1", Name: "COMPOSIO_SEARCH_TOOLS", Arguments: searchInput}),
		toolCalls(genkitxtest.ToolCall{ID: "c2", Name: "COMPOSIO_SEARCH_TOOLS", Arguments: searchInput}),
		genkitxtest.Turn{Text: "xong"},
	)

	events := h.runAll(t, "x")

	require.Zero(t, countLabel(statusLabels(events), "composio_unavailable"))
	require.Equal(t, 2, ext.callCount())
}

func TestRun_AskComposioToolParksThenRunsWithTheParkedInputOnApproval(t *testing.T) {
	const executeInput = `{"tools":[{"tool_slug":"GITHUB_GET_THE_AUTHENTICATED_USER","arguments":{}}]}`
	ext := okSearch()
	tool := composioTool("COMPOSIO_MULTI_EXECUTE_TOOL", appmodel.PolicyAsk)

	parkHarness := composioHarness(t, ext, tool)
	parkHarness.server.Push(toolCalls(genkitxtest.ToolCall{ID: "call_1", Name: "COMPOSIO_MULTI_EXECUTE_TOOL", Arguments: executeInput}))
	terminal, err := parkHarness.execute(t, tenantContext(), "Lấy hồ sơ GitHub của tôi.")
	require.NoError(t, err)
	require.Equal(t, model.Finish{Parked: true}, terminal)
	require.Zero(t, ext.callCount(), "an ask tool never runs before approval (OD-2)")
	parked := parkHarness.store.parked(t)
	require.Len(t, parked.Approvals, 1)
	require.NotNil(t, parked.Approvals[0].ToolID)
	require.Equal(t, tool.ToolID, *parked.Approvals[0].ToolID)
	input := eventsOf[model.ToolInputAvailable](parkHarness.sink.all())[0]
	require.Equal(t, model.LineComposio, input.Line)

	h := composioHarness(t, ext, tool)
	h.parkedState(t, parkedWith(toolReq("call_1", "COMPOSIO_MULTI_EXECUTE_TOOL", executeInput)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.server.Push(genkitxtest.Turn{Text: "Đây là hồ sơ."})
	_, err = h.resume(t, tenantContext())
	require.NoError(t, err)
	require.Equal(t, 1, ext.callCount())
	require.JSONEq(t, executeInput, string(ext.inputs[0]))
	response := eventsOf[model.ToolApprovalResponse](h.sink.all())[0]
	require.Equal(t, model.LineComposio, response.Line)
	require.Equal(t, composioName, response.Source)
	row := h.audit.forCall(t, "call_1").Metadata
	require.Equal(t, "success", row["status"])
	require.Equal(t, "composio", row["source"])
	require.Equal(t, "appr_1", row["approvalId"])
	require.Equal(t, []string{"github", "gmail"}, row["toolkits"])
}

func TestResume_DeniedComposioCallNeverRunsAndIsAuditedAsComposio(t *testing.T) {
	ext := okSearch()
	h := composioHarness(t, ext, composioTool("COMPOSIO_MULTI_EXECUTE_TOOL", appmodel.PolicyAsk))
	h.parkedState(t, parkedWith(toolReq("call_1", "COMPOSIO_MULTI_EXECUTE_TOOL", `{}`)))
	h.decisions(dec("appr_1", "call_1", false, false))
	h.server.Push(genkitxtest.Turn{Text: "Bạn đã từ chối."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Zero(t, ext.callCount())
	row := h.audit.forCall(t, "call_1").Metadata
	require.Equal(t, "denied", row["status"])
	require.Equal(t, "composio", row["source"])
}
