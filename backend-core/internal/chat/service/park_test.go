package service_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const parkedLogMessage = "chat run parked"

// askNote is a manifest whose create_note tool takes a title; the harness' closed empty schema would refuse it, and the
// run never validates an ask input before the owner decided (R3 checks it again at resume).
func askNote(policy appmodel.Policy) appmodel.OfferedAppTool {
	return offeredFixtureSchema("sample", "create_note", policy, map[string]any{"type": "object", "additionalProperties": false,
		"properties": map[string]any{"title": map[string]any{"type": "string"}}})
}

func toolCalls(calls ...genkitxtest.ToolCall) genkitxtest.Turn {
	return genkitxtest.Turn{ToolCalls: calls}
}

func TestRun_AskToolParksWithoutCalling(t *testing.T) {
	h := newHarness(t, withFrozenClock)
	h.appTools.offer(askNote(appmodel.PolicyAsk))
	h.server.Push(toolCalls(genkitxtest.ToolCall{ID: "call_1", Name: "app_sample_create_note", Arguments: `{"title":"Mua sữa"}`}))

	terminal, err := h.execute(t, tenantContext(), "ghi chú: mua sữa")

	require.NoError(t, err)
	require.Equal(t, model.Finish{Parked: true}, terminal)
	require.Empty(t, h.apps.calls, "an ask tool never runs before approval")

	parked := h.store.parked(t)
	require.Equal(t, "awaiting_approval", string(parked.Run.Status))
	require.Len(t, parked.Approvals, 1)
	a := parked.Approvals[0]
	require.Regexp(t, `^appr_[0-9a-f]{32}$`, a.ID)
	require.Equal(t, "call_1", a.ToolCallID)
	require.Equal(t, "app_sample_create_note", a.ToolName)
	require.Equal(t, h.run.ID, a.RunID)
	require.Equal(t, h.run.ConversationID, a.ConversationID)
	require.Equal(t, approvalmodel.StatusPending, a.Status)
	require.Equal(t, frozenNow.Add(testApprovalTTL), a.ExpiresAt)
	want, err := service.InputSHA256(map[string]any{"title": "Mua sữa"})
	require.NoError(t, err)
	require.Equal(t, want, a.InputSHA256, "one hash helper for park, resume (R3) and audit (R20)")
	require.NotNil(t, a.ToolID, "the approval names the tool row, for always-allow")

	var state model.ParkedRun
	require.NoError(t, json.Unmarshal(parked.State, &state))
	require.Equal(t, 1, state.Version)
	require.Equal(t, h.run.ID, state.OriginRunID)
	require.Len(t, state.PartialResponses, 1)
	require.Nil(t, state.PartialResponses[0])
	require.Equal(t, 1, state.StepsUsed)
	require.Len(t, state.Messages, 1, "the run's own messages end with the model message that asked: no tool message yet")
	require.Equal(t, "call_1", state.Messages[0].Content[0].ToolRequest.Ref)

	events := h.eventsFor(t)
	require.Equal(t, a.ID, events.approvalRequest("call_1").ApprovalID)
	require.Equal(t, []string{"tool-input-available", "tool-approval-request"}, events.typesFor("call_1"))
	require.Len(t, eventsOf[model.Usage](h.sink.all()), 1, "a parked run still reports its usage")

	require.NotContains(t, h.store.stepKinds(), "citation_check", "a parked answer is not citation-checked")
	require.NotContains(t, h.store.stepKinds(), "compaction")
	require.Equal(t, 1, h.logs.count(parkedLogMessage))
	require.Zero(t, h.logs.count("chat run loop finished"), "the parked line replaces the finished line")
	require.Empty(t, h.audit.events, "R20 audits a call when its approval closes, so parking writes no row")
	require.Empty(t, h.store.finishedApprovals())

	stored := string(parked.Assistant.Parts)
	require.Contains(t, stored, `"state":"approval-requested"`)
	require.Contains(t, stored, `"approval":{"id":"`+a.ID+`"}`)
	require.NotContains(t, stored, "output-error", "a parked call is not an unfinished tool the run closes with an error")
}

func TestRun_MixedBatchParksOnlyAskCalls(t *testing.T) {
	h := newHarness(t)
	h.kbReturnsOneSource()
	h.appTools.offer(offeredFixture("sample", "echo_time", appmodel.PolicyAuto))
	h.appTools.offer(askNote(appmodel.PolicyAsk))
	h.appTools.offer(offeredFixtureSchema("sample", "delete_note", appmodel.PolicyAsk, map[string]any{"type": "object", "additionalProperties": false,
		"properties": map[string]any{"id": map[string]any{"type": "string"}}}))
	h.server.Push(toolCalls(
		genkitxtest.ToolCall{ID: "c1", Name: "kb_search", Arguments: `{"query":"x"}`},
		genkitxtest.ToolCall{ID: "c2", Name: "app_sample_create_note", Arguments: `{"title":"a"}`},
		genkitxtest.ToolCall{ID: "c3", Name: "app_sample_echo_time", Arguments: `{}`},
		genkitxtest.ToolCall{ID: "c4", Name: "app_sample_delete_note", Arguments: `{"id":"1"}`},
	))
	h.apps.reply(appclient.AppResult{ModelOutput: json.RawMessage(`"t"`), UIOutput: json.RawMessage(`{}`), Attempts: 1})

	terminal, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Equal(t, model.Finish{Parked: true}, terminal)
	require.Len(t, h.apps.calls, 1, "only the auto App tool ran")
	require.Equal(t, "echo_time", h.apps.calls[0].App.Tool.Name)
	require.Len(t, h.tools.seen(), 1, "the KB call ran now")
	parked := h.store.parked(t)
	var state model.ParkedRun
	require.NoError(t, json.Unmarshal(parked.State, &state))
	require.Len(t, state.PartialResponses, 4, "one slot per tool request, in request order")
	require.NotNil(t, state.PartialResponses[0])
	require.Nil(t, state.PartialResponses[1])
	require.NotNil(t, state.PartialResponses[2])
	require.Nil(t, state.PartialResponses[3])
	require.Equal(t, "c1", state.PartialResponses[0].ToolResponse.Ref)
	require.Equal(t, "c3", state.PartialResponses[2].ToolResponse.Ref)
	require.Equal(t, 1, state.NextSource, "the run-wide source numbering travels with the parked state")
	require.Len(t, parked.Approvals, 2)
	require.Equal(t, []string{"c2", "c4"}, []string{parked.Approvals[0].ToolCallID, parked.Approvals[1].ToolCallID}, "approvals follow request order")
	require.Len(t, h.audit.events, 2, "the two calls that ran (KB and auto App) are audited now; the parked ones are not")
	require.Len(t, h.store.finishedApprovals(), 0)
}

func TestRun_RunCapReachedBeforeParkFailsInstead(t *testing.T) {
	h := newHarness(t, withRunCap(&fakeBudget{cap: 0.001}))
	h.appTools.offer(askNote(appmodel.PolicyAsk))
	cost := 0.002
	h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "app_sample_create_note", Arguments: `{"title":"a"}`}}, Cost: &cost})

	terminal, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Equal(t, "RUN_BUDGET_EXCEEDED", terminal.(model.Error).Code)
	require.Zero(t, h.store.parkCount())
	closed := h.store.finishedApprovals()
	require.Len(t, closed, 1)
	require.Equal(t, approvalmodel.StatusCancelled, closed[0].Status, "R6: written cancelled, never pending")
	require.Equal(t, "call_1", closed[0].ToolCallID)
	require.Equal(t, 1, h.audit.countStatus("cancelled"), "a call the owner never saw still has its audit row")
	require.Equal(t, closed[0].ID, h.audit.only(t).Metadata["approvalId"])
	require.Contains(t, h.eventsFor(t).toolError("call_1").ErrorText, "RUN_BUDGET_EXCEEDED", "the part the browser showed is closed, not left asking")
}

func TestRun_StopRequestedBeforeParkCancels(t *testing.T) {
	h := newHarness(t)
	h.appTools.offer(askNote(appmodel.PolicyAsk))
	h.control.stopAfter = 3 // checks: before the model step, before the tool batch, before the park
	h.server.Push(toolCalls(genkitxtest.ToolCall{ID: "call_1", Name: "app_sample_create_note", Arguments: `{"title":"a"}`}))

	terminal, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Equal(t, model.Finish{Cancelled: true}, terminal)
	require.Zero(t, h.store.parkCount())
	closed := h.store.finishedApprovals()
	require.Len(t, closed, 1)
	require.Equal(t, approvalmodel.StatusCancelled, closed[0].Status)
}

func TestRun_ParkAfterLeaseLossWritesNothing(t *testing.T) {
	h := newHarness(t)
	h.appTools.offer(askNote(appmodel.PolicyAsk))
	h.server.Push(toolCalls(genkitxtest.ToolCall{ID: "call_1", Name: "app_sample_create_note", Arguments: `{"title":"a"}`}))
	h.store.failPark(errors.ErrRunLeaseLost)

	_, err := h.execute(t, tenantContext(), "x")

	require.ErrorIs(t, err, errors.ErrRunLeaseLost)
	require.Zero(t, h.store.parkCount())
	require.Empty(t, h.store.finished, "nothing else is written for a run another executor owns now")
}

func TestRun_AnAskToolTheModelNeverSawIsNotParked(t *testing.T) {
	h := newHarness(t)
	h.appTools.offer(askNote(appmodel.PolicyOff)) // off tools are never offered: the model names one anyway
	h.server.Push(
		toolCalls(genkitxtest.ToolCall{ID: "call_1", Name: "app_sample_create_note", Arguments: `{"title":"a"}`}),
		genkitxtest.Turn{Text: "xong"},
	)

	terminal, err := h.execute(t, tenantContext(), "x")

	require.NoError(t, err)
	require.Equal(t, model.Finish{}, terminal)
	require.Zero(t, h.store.parkCount())
	require.True(t, strings.Contains(h.toolResponseText(t, 1, "call_1"), "VALIDATION_FAILED"))
}
