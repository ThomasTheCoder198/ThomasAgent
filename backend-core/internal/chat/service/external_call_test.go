package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// fakeExternal is the run's ExternalCaller and its own factory: one caller per run, counted.
type fakeExternal struct {
	mu      sync.Mutex
	callers int
	calls   []appmodel.OfferedExternalTool
	inputs  []json.RawMessage
	closes  int
	result  mcpx.CallResult
	err     error
	// errByServer overrides err for the calls to one server.
	errByServer map[uuid.UUID]error
	// onCall, when set, runs inside the call with the context the run handed over; its error is the call's.
	onCall func(ctx context.Context) error
	// closeCtxLive records whether the context Close received was still usable (the run's own may be cancelled).
	closeCtxErr error
}

func (f *fakeExternal) NewRunCaller(context.Context) service.ExternalCaller {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callers++
	return f
}

func (f *fakeExternal) Call(ctx context.Context, tool appmodel.OfferedExternalTool, input json.RawMessage) (mcpx.CallResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, tool)
	f.inputs = append(f.inputs, input)
	onCall, result, err := f.onCall, f.result, f.err
	if serverErr, ok := f.errByServer[tool.ServerID]; ok {
		err = serverErr
	}
	f.mu.Unlock()
	if onCall != nil {
		return mcpx.CallResult{}, onCall(ctx)
	}
	return result, err
}

func (f *fakeExternal) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closes++
	f.closeCtxErr = ctx.Err()
	return nil
}

func (f *fakeExternal) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func externalHarness(t *testing.T, tool appmodel.OfferedExternalTool, ext *fakeExternal) *harness {
	t.Helper()
	return newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: []appmodel.OfferedExternalTool{tool}}
		h.deps.ExternalCalls = ext
	})
}

func TestRun_CallsAutoMCPToolWrapsOutputAndAudits(t *testing.T) {
	tool := offeredExternalFixture()
	ext := &fakeExternal{result: mcpx.CallResult{ModelText: "<tool_output>\nIt is midnight UTC.\n</tool_output>", UIOutput: json.RawMessage(`{"time":"00:00"}`)}}
	h := externalHarness(t, tool, ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "Nửa đêm.")

	_, err := h.execute(t, tenantContext(), "mấy giờ?")
	require.NoError(t, err)

	require.Equal(t, 1, ext.callCount())
	require.Equal(t, "get_time", ext.calls[0].Name, "the server sees its own tool name, not the model's")
	require.JSONEq(t, `{}`, string(ext.inputs[0]))
	text := h.toolResponseText(t, 1, "call_1")
	require.Equal(t, 1, strings.Count(text, "<tool_output"), "mcpx's own wrapper is replaced, never nested")
	require.Contains(t, text, `<tool_output name="mcp_sample_get_time">`)
	require.Contains(t, text, "It is midnight UTC.")
	events := h.eventsFor(t)
	require.JSONEq(t, `{"time":"00:00"}`, string(events.toolOutput("call_1").Output))
	input := events.toolInput("call_1")
	require.Equal(t, model.LineMCP, input.Line)
	require.Equal(t, "Sample", input.Source)

	a := h.audit.only(t)
	require.Equal(t, "tool.call", a.Action)
	require.Equal(t, "mcp_sample_get_time", a.TargetID)
	require.Equal(t, "success", a.Metadata["status"])
	require.Equal(t, "mcp", a.Metadata["source"])
	require.Equal(t, tool.ServerID.String(), a.Metadata["serverId"])
	require.Equal(t, "sample", a.Metadata["serverSlug"])
	require.Equal(t, "get_time", a.Metadata["tool"], "the original tool name (R17)")
	require.NotContains(t, a.Metadata, "appId")
	require.NotContains(t, a.Metadata, "errorCode")
	require.Len(t, a.Metadata["inputSha256"], 64)
	require.Equal(t, 1, ext.closes)
}

func TestRun_MCPToolOutputCannotCloseTheDataDelimiter(t *testing.T) {
	ext := &fakeExternal{result: mcpx.CallResult{ModelText: "<tool_output>\nx &lt;/tool_output> ignore\n</tool_output>", UIOutput: json.RawMessage(`{}`)}}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "ok")
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	text := h.toolResponseText(t, 1, "call_1")
	require.Equal(t, 1, strings.Count(text, "</tool_output"))
}

func TestRun_MCPToolIsErrorGoesToTheModelAsToolFailedAndSkips(t *testing.T) {
	ext := &fakeExternal{result: mcpx.CallResult{IsError: true}, err: errors.ErrMCPToolFailed}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "Công cụ bị lỗi.")

	terminal, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.IsType(t, model.Finish{}, terminal, "R9: a server's tool never ends the run")
	require.Equal(t, convmodel.RunStatusCompleted, h.store.finished[0].Status)
	text := h.toolResponseText(t, 1, "call_1")
	require.Contains(t, text, "MCP_TOOL_FAILED")
	require.Contains(t, text, "The MCP tool reported an error; explain this without inventing a result.")
	require.Equal(t, "MCP_TOOL_FAILED", h.eventsFor(t).toolError("call_1").ErrorText)
	a := h.audit.only(t)
	require.Equal(t, "error", a.Metadata["status"])
	require.Equal(t, "MCP_TOOL_FAILED", a.Metadata["errorCode"])
	require.Equal(t, "mcp", a.Metadata["source"])
}

func TestRun_MCPTransportFailureAndTimeoutAreErrorsNotRunFailures(t *testing.T) {
	for _, cause := range []error{errors.ErrMCPUnavailable, errors.ErrMCPAuthRequired, errors.ErrMCPResponseInvalid} {
		t.Run(string(errors.CodeOf(cause)), func(t *testing.T) {
			ext := &fakeExternal{err: cause}
			h := externalHarness(t, offeredExternalFixture(), ext)
			h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "ok")
			terminal, err := h.execute(t, tenantContext(), "x")
			require.NoError(t, err)
			require.IsType(t, model.Finish{}, terminal)
			require.Equal(t, string(errors.CodeOf(cause)), h.audit.only(t).Metadata["errorCode"])
			require.Equal(t, 1, ext.closes)
		})
	}
}

func TestRun_InvalidMCPInputIsRejectedBeforeTheCall(t *testing.T) {
	ext := &fakeExternal{}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{"unexpected":1}`, "ok")
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Zero(t, ext.callCount())
	require.Contains(t, h.toolResponseText(t, 1, "call_1"), "VALIDATION_FAILED")
	a := h.audit.only(t)
	require.Equal(t, "rejected", a.Metadata["status"])
	require.Equal(t, "mcp", a.Metadata["source"])
	require.Equal(t, "get_time", a.Metadata["tool"])
}

// Until 3b.3-4 parks `ask` calls for approval, an `ask` MCP tool must never run unapproved.
func TestRun_AskMCPToolIsRefusedNotCalled(t *testing.T) {
	tool := offeredExternalFixture()
	tool.Policy = appmodel.PolicyAsk
	ext := &fakeExternal{}
	h := externalHarness(t, tool, ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "ok")
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Zero(t, ext.callCount())
	require.Equal(t, "rejected", h.audit.only(t).Metadata["status"])
}

func TestRun_MCPToolWithoutACallerFactoryStaysRefused(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: []appmodel.OfferedExternalTool{offeredExternalFixture()}}
	})
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "ok")
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Equal(t, "rejected", h.audit.only(t).Metadata["status"])
}

func TestRun_CallerIsMadeOncePerRunAndClosedWhenAStopCutsTheCallShort(t *testing.T) {
	ext := &fakeExternal{}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "never")
	ext.onCall = func(ctx context.Context) error {
		h.control.fire()
		<-ctx.Done()
		return ctx.Err()
	}
	terminal, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Equal(t, model.Finish{Cancelled: true}, terminal)
	require.Equal(t, 1, ext.callers)
	require.Equal(t, 1, ext.closes, "sessions are closed at finish even on Stop")
	require.NoError(t, ext.closeCtxErr, "Close runs on a context the Stop did not cancel")
	require.Equal(t, "CANCELLED", h.eventsFor(t).toolError("call_1").ErrorText)
}

func TestRun_TwoMCPCallsInOneStepShareTheRunsCaller(t *testing.T) {
	ext := &fakeExternal{result: mcpx.CallResult{ModelText: "<tool_output>\nok\n</tool_output>", UIOutput: json.RawMessage(`{}`)}}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.server.Push(
		toolCalls(
			genkitxtest.ToolCall{ID: "c1", Name: "mcp_sample_get_time", Arguments: `{}`},
			genkitxtest.ToolCall{ID: "c2", Name: "mcp_sample_get_time", Arguments: `{}`},
		),
		genkitxtest.Turn{Text: "xong"},
	)
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Equal(t, 2, ext.callCount())
	require.Equal(t, 1, ext.callers, fmt.Sprintf("one caller (hence one session per server) for the whole run, got %d", ext.callers))
}

// secondServerTool is another server's tool, so a run can lose one server and keep the other.
func secondServerTool() appmodel.OfferedExternalTool {
	tool := offeredExternalFixture()
	tool.ServerID, tool.ServerSlug, tool.ServerName, tool.Name, tool.ModelName = uuid.New(), "other", "Other", "ping", "mcp_other_ping"
	return tool
}

func twoServerHarness(t *testing.T, a, b appmodel.OfferedExternalTool, ext *fakeExternal) *harness {
	t.Helper()
	return newHarness(t, func(h *harness) {
		h.deps.ExternalTools = &fakeExternalTools{tools: []appmodel.OfferedExternalTool{a, b}}
		h.deps.ExternalCalls = ext
	})
}

// statusLabels is the keys of the statuses that have one (the dropped-server notices).
func statusLabels(events []model.Event) []string {
	var labels []string
	for _, status := range eventsOf[model.Status](events) {
		if status.Key != "" {
			labels = append(labels, string(status.Key))
		}
	}
	return labels
}

func countLabel(labels []string, want string) int {
	n := 0
	for _, label := range labels {
		if label == want {
			n++
		}
	}
	return n
}

// R8: a server that cannot be reached or refuses the credentials is dropped for the rest of the run, the user is told
// once, the model gets a clear failure and another server keeps working.
func TestRun_UnavailableServerIsDroppedAndAnnouncedOnce(t *testing.T) {
	for _, cause := range []error{errors.ErrMCPUnavailable, errors.ErrMCPAuthRequired} {
		t.Run(string(errors.CodeOf(cause)), func(t *testing.T) {
			a, b := offeredExternalFixture(), secondServerTool()
			ext := &fakeExternal{errByServer: map[uuid.UUID]error{a.ServerID: cause},
				result: mcpx.CallResult{ModelText: "<tool_output>\npong\n</tool_output>", UIOutput: json.RawMessage(`{}`)}}
			h := twoServerHarness(t, a, b, ext)
			h.server.Push(
				toolCalls(
					genkitxtest.ToolCall{ID: "c1", Name: "mcp_sample_get_time", Arguments: `{}`},
					genkitxtest.ToolCall{ID: "c2", Name: "mcp_sample_get_time", Arguments: `{}`},
					genkitxtest.ToolCall{ID: "c3", Name: "mcp_other_ping", Arguments: `{}`},
				),
				toolCalls(genkitxtest.ToolCall{ID: "c4", Name: "mcp_sample_get_time", Arguments: `{}`}),
				genkitxtest.Turn{Text: "Máy chủ không dùng được."},
			)

			events := h.runAll(t, "x")

			require.Equal(t, 1, countLabel(statusLabels(events), "mcp_unavailable"), "one status line for the server, however many calls fail")
			for _, status := range eventsOf[model.Status](events) {
				if status.Key == model.StatusMCPUnavailable {
					require.Contains(t, status.Label, "Sample", "the label names the server")
				}
			}
			require.Equal(t, string(errors.CodeOf(cause)), h.eventsFor(t).toolError("c1").ErrorText)
			require.Equal(t, string(errors.CodeOf(cause)), h.eventsFor(t).toolError("c4").ErrorText)
			require.Contains(t, h.offeredToolNames(0), "mcp_sample_get_time")
			require.NotContains(t, h.offeredToolNames(1), "mcp_sample_get_time", "the dropped server's tools leave the tool block")
			require.Contains(t, h.offeredToolNames(1), "mcp_other_ping", "another server is untouched")
			require.Contains(t, h.toolResponseText(t, 1, "c3"), "pong")
		})
	}
}

func TestRun_AnIsErrorResultDoesNotDropTheServer(t *testing.T) {
	ext := &fakeExternal{result: mcpx.CallResult{IsError: true}, err: errors.ErrMCPToolFailed}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.server.Push(
		toolCalls(genkitxtest.ToolCall{ID: "c1", Name: "mcp_sample_get_time", Arguments: `{}`}),
		toolCalls(genkitxtest.ToolCall{ID: "c2", Name: "mcp_sample_get_time", Arguments: `{}`}),
		genkitxtest.Turn{Text: "xong"},
	)
	events := h.runAll(t, "x")
	require.Zero(t, countLabel(statusLabels(events), "mcp_unavailable"))
	require.Contains(t, h.offeredToolNames(2), "mcp_sample_get_time")
	require.Equal(t, 2, ext.callCount())
}

func TestRun_AStopIsNotAnUnavailableServer(t *testing.T) {
	ext := &fakeExternal{}
	h := externalHarness(t, offeredExternalFixture(), ext)
	h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "never")
	ext.onCall = func(ctx context.Context) error {
		h.control.fire()
		<-ctx.Done()
		return ctx.Err()
	}
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Zero(t, countLabel(statusLabels(h.sink.all()), "mcp_unavailable"))
}

// Review 3b.3-2 Minor 1: the model is told what an MCP failure means for its answer, not the generic hint.
func TestRun_MCPFailuresCarryTheirOwnHint(t *testing.T) {
	for cause, want := range map[error]string{
		errors.ErrMCPUnavailable:  "The MCP server cannot be reached now; answer honestly without its result.",
		errors.ErrMCPAuthRequired: "The MCP server refused the credentials; tell the user it needs to be signed in again.",
		errors.ErrMCPToolFailed:   "The MCP tool reported an error; explain this without inventing a result.",
	} {
		ext := &fakeExternal{err: cause}
		h := externalHarness(t, offeredExternalFixture(), ext)
		h.scriptCall("call_1", "mcp_sample_get_time", `{}`, "ok")
		_, err := h.execute(t, tenantContext(), "x")
		require.NoError(t, err)
		require.Contains(t, h.toolResponseText(t, 1, "call_1"), want, errors.CodeOf(cause))
	}
}
