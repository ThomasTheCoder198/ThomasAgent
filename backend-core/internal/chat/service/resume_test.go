package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const (
	continuedMessageID = "asst_1"
	parkedNarration    = "Tôi sẽ tạo ghi chú."
)

// reqSpec is one tool request of the parked model message.
type reqSpec struct{ ref, tool, input string }

func toolReq(ref, tool, input string) reqSpec { return reqSpec{ref: ref, tool: tool, input: input} }

// parkedSpec describes the batch a run parked on: its requests, which slots already have a response (the KB and `auto`
// calls that ran before the park), and what the chain had used.
type parkedSpec struct {
	reqs     []reqSpec
	answered map[int]bool
	stepsN   int
	costUSD  float64
}

func parkedWith(reqs ...reqSpec) parkedSpec {
	return parkedSpec{reqs: reqs, answered: map[int]bool{}, stepsN: 1}
}

func (p parkedSpec) withPartial(slots ...int) parkedSpec {
	for _, slot := range slots {
		p.answered[slot] = true
	}
	return p
}

func (p parkedSpec) steps(n int) parkedSpec    { p.stepsN = n; return p }
func (p parkedSpec) cost(c float64) parkedSpec { p.costUSD = c; return p }

// parkedFixture is what the store would hold for the parked run: its state, its approvals and the stored message.
type parkedFixture struct {
	OriginRunID uuid.UUID
	spec        parkedSpec
	state       chatmodel.ParkedRun
	approvals   map[string]*approvalmodel.Approval // by approval id
	clientInput map[string]string                  // an input the stored part shows instead of the parked one
}

// approvalIDFor names the approval of a call: "call_1" and "c2" give appr_1 and appr_2.
func approvalIDFor(ref string) string {
	return "appr_" + strings.TrimLeft(ref, "abcdefghijklmnopqrstuvwxyz_")
}

func dec(approvalID, callID string, approved, always bool) approvalmodel.Decision {
	return approvalmodel.Decision{ApprovalID: approvalID, ToolCallID: callID, Approved: approved, Always: always}
}

// parkedState stores the state of a run that parked on spec, and offers the App tools its requests name (like the
// toolset the continuation sees). The decisions come next (decisions).
func (h *harness) parkedState(t *testing.T, spec parkedSpec) *parkedFixture {
	t.Helper()
	fix := &parkedFixture{OriginRunID: uuid.New(), spec: spec, approvals: map[string]*approvalmodel.Approval{}, clientInput: map[string]string{}}
	var requests []*ai.Part
	partial := make([]*ai.Part, len(spec.reqs))
	requests = append(requests, ai.NewTextPart(parkedNarration))
	for i, rq := range spec.reqs {
		var input any
		require.NoError(t, json.Unmarshal([]byte(rq.input), &input))
		requests = append(requests, ai.NewToolRequestPart(&ai.ToolRequest{Name: rq.tool, Ref: rq.ref, Input: input}))
		if spec.answered[i] {
			partial[i] = ai.NewToolResponsePart(&ai.ToolResponse{Name: rq.tool, Ref: rq.ref, Output: "answered " + rq.ref})
			continue
		}
		sha, err := service.InputSHA256(input)
		require.NoError(t, err)
		fix.approvals[approvalIDFor(rq.ref)] = &approvalmodel.Approval{ID: approvalIDFor(rq.ref), RunID: fix.OriginRunID,
			ConversationID: testConversationID, ToolCallID: rq.ref, ToolName: rq.tool, InputSHA256: sha, Status: approvalmodel.StatusPending}
		h.offerForResume(rq.tool)
	}
	fix.state = chatmodel.ParkedRun{Version: chatmodel.ParkedRunVersion, Messages: []*ai.Message{ai.NewMessage(ai.RoleModel, nil, requests...)},
		PartialResponses: partial, StepsUsed: spec.stepsN, ChainCostUSD: spec.costUSD, OriginRunID: fix.OriginRunID}
	h.parkedFix = fix
	return fix
}

// offerForResume makes the tool a parked request names available to the continuation, with the schema its input needs.
func (h *harness) offerForResume(modelName string) {
	rest, ok := strings.CutPrefix(modelName, "app_sample_")
	if !ok {
		return
	}
	policy := appmodel.PolicyAsk
	if strings.HasPrefix(rest, "echo") {
		policy = appmodel.PolicyAuto
	}
	h.appTools.offer(offeredFixtureSchema("sample", rest, policy, map[string]any{"type": "object", "additionalProperties": false,
		"properties": map[string]any{"title": map[string]any{"type": "string"}, "id": map[string]any{"type": "string"}}}))
}

// decisions records the owner's decisions on the approvals and publishes the resume state the worker reads: the parked
// state, the decided approvals, and the stored message as BeginContinuation left it (its parts `approval-responded`).
func (h *harness) decisions(decisions ...approvalmodel.Decision) {
	h.parkedFix.decide(decisions...)
	h.publishResume()
}

func (h *harness) decisionsWithClientInput(clientInput string, decisions ...approvalmodel.Decision) {
	for _, d := range decisions {
		h.parkedFix.clientInput[d.ToolCallID] = clientInput
	}
	h.decisions(decisions...)
}

func (f *parkedFixture) decide(decisions ...approvalmodel.Decision) {
	user := testUserID
	for _, d := range decisions {
		a := f.approvals[d.ApprovalID]
		a.Status, a.Always, a.DecidedBy = approvalmodel.StatusDenied, d.Always, &user
		if d.Approved {
			a.Status = approvalmodel.StatusApproved
		}
	}
}

func (h *harness) publishResume() {
	fix := h.parkedFix
	state, err := json.Marshal(fix.state)
	if err != nil {
		panic(err)
	}
	var approvals []approvalmodel.Approval
	parts := []map[string]any{{"type": "text", "text": parkedNarration, "state": "done"}}
	for i, rq := range fix.spec.reqs {
		line, source := "app", "Sample"
		if strings.HasPrefix(rq.tool, "kb_") {
			line, source = "kb", chatmodel.SourceKB
		}
		var input any
		_ = json.Unmarshal([]byte(rq.input), &input)
		if override, ok := fix.clientInput[rq.ref]; ok {
			_ = json.Unmarshal([]byte(override), &input)
		}
		part := map[string]any{"type": "dynamic-tool", "toolName": rq.tool, "toolCallId": rq.ref, "input": input,
			"toolMetadata": map[string]any{"line": line, "source": source}}
		if fix.spec.answered[i] {
			part["state"], part["output"] = "output-available", map[string]any{}
		} else {
			a := fix.approvals[approvalIDFor(rq.ref)]
			approvals = append(approvals, *a)
			part["state"], part["approval"] = "approval-responded", map[string]any{"id": a.ID, "approved": a.Status == approvalmodel.StatusApproved}
		}
		parts = append(parts, part)
	}
	raw, err := json.Marshal(parts)
	if err != nil {
		panic(err)
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.resume = convmodel.ResumeState{Parked: state, Approvals: approvals,
		Message: convmodel.Message{ID: continuedMessageID, Role: "assistant", Parts: raw}}
}

// setInputSHA256 changes the hash an approval recorded, so the parked input no longer matches what was approved.
func (h *harness) setApprovalInputSHA256(approvalID, sha string) {
	h.parkedFix.approvals[approvalID].InputSHA256 = sha
	h.publishResume()
}

// resume executes the continuation run: the user message and the stored (parked) assistant message are in the
// conversation, and the run row says which run it continues.
func (h *harness) resume(t *testing.T, ctx context.Context) (chatmodel.Event, error) {
	t.Helper()
	h.seed("tạo ghi chú")
	h.store.mu.Lock()
	h.store.messages = append(h.store.messages, convmodel.Message{ID: continuedMessageID, Role: "assistant", Seq: int64(len(h.store.messages) + 1),
		Parts: h.store.resume.Message.Parts})
	h.store.mu.Unlock()
	parent := h.parkedFix.OriginRunID
	h.run.ResumedFromRunID, h.run.AssistantMessageID = &parent, continuedMessageID
	return h.service(t).Execute(ctx, h.input())
}

func (h *harness) modelCalls() int { return len(h.server.Requests()) }

// toolResponseRefs are the tool_call_id of the tool messages in the nth provider request, in order.
func (h *harness) toolResponseRefs(request int) []string {
	var refs []string
	for _, m := range h.server.Requests()[request].Body["messages"].([]any) {
		message := m.(map[string]any)
		if message["role"] == "tool" {
			refs = append(refs, message["tool_call_id"].(string))
		}
	}
	return refs
}

// countToolRequestMessages is how many assistant messages of the nth request carry a tool call with this id.
func (h *harness) countToolRequestMessages(request int, callID string) int {
	n := 0
	for _, m := range h.server.Requests()[request].Body["messages"].([]any) {
		message := m.(map[string]any)
		calls, _ := message["tool_calls"].([]any)
		for _, c := range calls {
			if c.(map[string]any)["id"] == callID {
				n++
			}
		}
	}
	return n
}

// countText is how many messages of the nth request contain the text.
func (h *harness) countText(request int, text string) int {
	n := 0
	for _, m := range h.server.Requests()[request].Body["messages"].([]any) {
		raw, _ := json.Marshal(m)
		if strings.Contains(string(raw), text) {
			n++
		}
	}
	return n
}

func eventName(event chatmodel.Event) string {
	switch event.(type) {
	case chatmodel.Start:
		return "start"
	case chatmodel.ToolApprovalResponse:
		return "tool-approval-response"
	case chatmodel.ToolOutputAvailable:
		return "tool-output-available"
	case chatmodel.ToolOutputError:
		return "tool-output-error"
	case chatmodel.ToolOutputDenied:
		return "tool-output-denied"
	case chatmodel.ToolInputAvailable:
		return "tool-input-available"
	default:
		return ""
	}
}

func (h *harness) emittedTypes() []string {
	var out []string
	for _, event := range h.sink.all() {
		if name := eventName(event); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// auditFor is the one audit row of a tool call.
func (f *fakeAudit) forCall(t *testing.T, callID string) auditRow {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var found []auditRow
	for _, e := range f.events {
		if e.Metadata["toolCallId"] == callID {
			found = append(found, auditRow{Metadata: e.Metadata})
		}
	}
	require.Len(t, found, 1, "exactly one audit row for %s", callID)
	return found[0]
}

type auditRow struct{ Metadata map[string]any }

// targetOf is the target_id of the one audit row of a tool call.
func (f *fakeAudit) targetOf(t *testing.T, callID string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.events {
		if e.Metadata["toolCallId"] == callID {
			return e.TargetID
		}
	}
	t.Fatalf("no audit row for %s", callID)
	return ""
}

func refsIn(messages []*ai.Message) []string {
	var refs []string
	for _, message := range messages {
		for _, part := range message.Content {
			switch {
			case part.ToolRequest != nil:
				refs = append(refs, part.ToolRequest.Ref)
			case part.ToolResponse != nil:
				refs = append(refs, part.ToolResponse.Ref)
			}
		}
	}
	return refs
}

func partField(t *testing.T, parts json.RawMessage, index int, key string) string {
	t.Helper()
	var list []map[string]any
	require.NoError(t, json.Unmarshal(parts, &list))
	raw, err := json.Marshal(list[index][key])
	require.NoError(t, err)
	return string(raw)
}

func okApp(h *harness) {
	h.apps.reply(appclient.AppResult{ModelOutput: json.RawMessage(`"ok"`), UIOutput: json.RawMessage(`{"id":"n1"}`), Attempts: 1})
}

func TestResume_ApprovedCallUsesOriginIdempotencyKey(t *testing.T) {
	h := newHarness(t)
	origin := h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.apps.reply(appclient.AppResult{ModelOutput: json.RawMessage(`"created"`), UIOutput: json.RawMessage(`{"id":"n1"}`)})
	h.server.Push(genkitxtest.Turn{Text: "Đã tạo ghi chú."})

	terminal, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, chatmodel.Finish{}, terminal)
	require.Len(t, h.apps.calls, 1)
	require.Equal(t, appclient.IdempotencyKey(origin.OriginRunID, "call_1"), h.apps.calls[0].IdempotencyKey)
	require.Equal(t, []string{"start", "tool-approval-response", "tool-output-available"}, h.emittedTypes()[:3])
	require.Equal(t, "success", h.audit.forCall(t, "call_1").Metadata["status"])
	require.Equal(t, "appr_1", h.audit.forCall(t, "call_1").Metadata["approvalId"])
	require.Equal(t, testUserID.String(), h.audit.forCall(t, "call_1").Metadata["approverUserId"])
	response := eventsOf[chatmodel.ToolApprovalResponse](h.sink.all())[0]
	require.Equal(t, chatmodel.ToolApprovalResponse{CallID: "call_1", ApprovalID: "appr_1", Approved: true, Line: chatmodel.LineApp, Source: "Sample"}, response,
		"the reason is never always-allow on the way back")
}

func TestResume_DeniedCallNeverRunsAndTellsModel(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", false, false))
	h.server.Push(genkitxtest.Turn{Text: "Bạn đã từ chối, tôi không tạo ghi chú."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Empty(t, h.apps.calls)
	require.Contains(t, h.toolResponseText(t, 0, "call_1"), "TOOL_APPROVAL_DENIED")
	require.Contains(t, h.toolResponseText(t, 0, "call_1"), "do not retry")
	require.Contains(t, h.emittedTypes(), "tool-output-denied")
	a := h.audit.forCall(t, "call_1")
	require.Equal(t, "denied", a.Metadata["status"])
	require.Equal(t, testUserID.String(), a.Metadata["approverUserId"])
	require.Equal(t, "appr_1", a.Metadata["approvalId"])
}

func TestResume_FillsResponsesInRequestOrder(t *testing.T) {
	h := newHarness(t)
	h.kbReturnsOneSource()
	h.parkedState(t, parkedWith(
		toolReq("c1", "kb_search", `{"query":"x"}`), toolReq("c2", "app_sample_create_note", `{"title":"a"}`),
		toolReq("c3", "app_sample_echo_time", `{}`), toolReq("c4", "app_sample_delete_note", `{"id":"1"}`),
	).withPartial(0, 2))
	h.decisions(dec("appr_2", "c2", true, false), dec("appr_4", "c4", false, false))
	okApp(h)
	h.server.Push(genkitxtest.Turn{Text: "xong"})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, []string{"c1", "c2", "c3", "c4"}, h.toolResponseRefs(0), "one response per request, in order")
	require.Len(t, h.apps.calls, 1, "only the approved call ran; the answered ones ran before the park")
}

func TestResume_HistoryExcludesTheContinuedMessage(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	okApp(h)
	h.server.Push(genkitxtest.Turn{Text: "xong"})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, continuedMessageID, h.store.historyExcluded)
	require.Equal(t, 1, h.countToolRequestMessages(0, "call_1"), "the parked request appears once, from the parked state")
	require.Equal(t, 1, h.countText(0, parkedNarration), "the stored message is not read again as history")
}

func TestResume_StepsAndCostCarryAcrossChain(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.deps.Config.MaxSteps = 3 }, withRunCap(&fakeBudget{cap: 0.5}))
	h.kbReturnsOneSource()
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)).steps(2).cost(0.4))
	h.decisions(dec("appr_1", "call_1", true, false))
	okApp(h)
	cost := 0.2
	h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_2", Name: "kb_search", Arguments: `{"query":"x"}`}}, Cost: &cost})

	terminal, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, "RUN_BUDGET_EXCEEDED", terminal.(chatmodel.Error).Code, "0.4 + 0.2 ≥ 0.5 before the next model step")
	require.Equal(t, 1, h.modelCalls())

	t.Run("a continuation that parks again", func(t *testing.T) {
		h := newHarness(t) // MaxSteps 6, no run cap
		origin := h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)).steps(1).cost(0.1))
		h.decisions(dec("appr_1", "call_1", true, false))
		h.appTools.offer(offeredFixture("sample", "delete_note", appmodel.PolicyAsk))
		okApp(h)
		cost := 0.05
		h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_2", Name: "app_sample_delete_note", Arguments: `{"id":"1"}`}}, Cost: &cost})

		terminal, err := h.resume(t, tenantContext())

		require.NoError(t, err)
		require.Equal(t, chatmodel.Finish{Parked: true}, terminal)
		again := h.store.parked(t)
		require.Equal(t, h.run.ID, again.Approvals[0].RunID, "the second park's approvals belong to the continuation run")
		var state chatmodel.ParkedRun
		require.NoError(t, json.Unmarshal(again.State, &state))
		require.Equal(t, origin.OriginRunID, state.OriginRunID, "OriginRunID stays the chain origin")
		require.Equal(t, 2, state.StepsUsed)
		require.InDelta(t, 0.15, state.ChainCostUSD, 1e-9)
		require.Equal(t, []string{"call_1", "call_1", "call_2"}, refsIn(state.Messages),
			"inputLen is taken before parked.Messages is appended: the first exchange (request + response) stays in the new state")
		require.Contains(t, h.store.continuedEnds, continuedMessageID, "ParkRun updates the message and clears the parent's pending_approval")
		// The approved call_2 later runs with Idempotency-Key = IdempotencyKey(origin, "call_2"): pinned by
		// TestResume_ApprovedCallUsesOriginIdempotencyKey, which resumes from a state whose OriginRunID is the chain origin.
	})
}

func TestResume_ClientSentInputIsIgnored(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"Mua sữa"}`)))
	h.decisionsWithClientInput(`{"title":"Chuyển 1 tỷ"}`, dec("appr_1", "call_1", true, false)) // the stored part shows another input
	okApp(h)
	h.server.Push(genkitxtest.Turn{Text: "xong"})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.JSONEq(t, `{"title":"Mua sữa"}`, string(h.apps.calls[0].Input), "the App receives the parked input only (R3)")
}

func TestResume_ParkedInputHashMismatchFails(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.setApprovalInputSHA256("appr_1", strings.Repeat("0", 64)) // pending_approval no longer matches what was approved
	h.server.Push(genkitxtest.Turn{Text: "xong"})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Empty(t, h.apps.calls)
	require.Contains(t, h.toolResponseText(t, 0, "call_1"), "INTERNAL_ERROR")
	require.Equal(t, "error", h.audit.forCall(t, "call_1").Metadata["status"])
	require.Equal(t, 1, h.logs.count("approved input hash mismatch"))
	require.Equal(t, `"output-error"`, partField(t, h.stored(t).Parts, 1, "state"), "the tool part ends with the error, never stays approved")
}

func TestResume_ApprovedCallRevalidatedAgainstCurrentSchema(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	// A version activated during the wait now requires "body" as well.
	h.appTools.offer(offeredFixtureSchema("sample", "create_note", appmodel.PolicyAsk,
		map[string]any{"type": "object", "additionalProperties": false, "required": []any{"title", "body"},
			"properties": map[string]any{"title": map[string]any{"type": "string"}, "body": map[string]any{"type": "string"}}}))
	h.server.Push(genkitxtest.Turn{Text: "xong"})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Empty(t, h.apps.calls)
	require.Contains(t, h.toolResponseText(t, 0, "call_1"), "VALIDATION_FAILED")
	require.Equal(t, "rejected", h.audit.forCall(t, "call_1").Metadata["status"])
}

func TestResume_StoredMessageIsUpdatedNotDuplicated(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	okApp(h)
	h.server.Push(genkitxtest.Turn{Text: "Đã tạo."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	parts := h.stored(t).Parts
	require.JSONEq(t, `"output-available"`, partField(t, parts, 1, "state"))
	require.JSONEq(t, `{"id":"appr_1","approved":true}`, partField(t, parts, 1, "approval"))
	require.Equal(t, "Đã tạo.", lastText(t, parts))
	require.Equal(t, []string{continuedMessageID}, h.store.continuedEnds, "FinishRun updates the existing message and clears the parent's pending_approval")
	require.Equal(t, 1, countMessages(h.store, continuedMessageID), "one stored message, never a second one")
}

func TestResume_DeniedPartEndsOutputDenied(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", false, false))
	h.server.Push(genkitxtest.Turn{Text: "Đã hủy."})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	parts := h.stored(t).Parts
	require.JSONEq(t, `"output-denied"`, partField(t, parts, 1, "state"))
	require.JSONEq(t, `{"id":"appr_1","approved":false}`, partField(t, parts, 1, "approval"), "approval is kept")
}

func TestResume_StopBeforeAnApprovedCallCancelsWithoutRunningIt(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.control.stopAfter = 1

	terminal, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, chatmodel.Finish{Cancelled: true}, terminal)
	require.Empty(t, h.apps.calls, "the owner approved, but a Stop came first: the call never ran")
	require.Zero(t, h.modelCalls())
	require.JSONEq(t, `"output-error"`, partField(t, h.stored(t).Parts, 1, "state"), "the part is closed, not left approved forever")
}

// A call the owner approved but a Stop cut off never ran, and its approval is already consumed: the audit row says so,
// with the approval and the approver, like every other path that closes a call that did not run.
func TestResume_StopBeforeAnApprovedCallAuditsItAsCancelled(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.control.stopAfter = 1

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	row := h.audit.forCall(t, "call_1")
	require.Equal(t, "cancelled", row.Metadata["status"])
	require.Equal(t, "appr_1", row.Metadata["approvalId"])
	require.Equal(t, testUserID.String(), row.Metadata["approverUserId"])
	require.Equal(t, "app_sample_create_note", h.audit.targetOf(t, "call_1"))
}

// A slot with no decided approval fails closed; its part must not stay `approval-responded` with no output, so the
// stream carries the closing event the UI expects.
func TestResume_AnUnansweredCallEmitsAnErrorEventAndClosesItsPart(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.publishResume() // no decision: the approval row is still pending
	h.server.Push(genkitxtest.Turn{Text: "xong"})

	_, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Empty(t, h.apps.calls)
	require.Equal(t, []string{"start", "tool-output-error"}, h.emittedTypes()[:2])
	require.JSONEq(t, `"output-error"`, partField(t, h.stored(t).Parts, 1, "state"))
	require.Contains(t, h.toolResponseText(t, 0, "call_1"), "INTERNAL_ERROR")
}

// An approval that closed without an answer (expired, cancelled, superseded) closes the part as denied: the same
// closing event the stored parts of such a run carry.
func TestResume_AClosedApprovalEmitsADeniedEventAndClosesItsPart(t *testing.T) {
	for _, status := range []approvalmodel.Status{approvalmodel.StatusExpired, approvalmodel.StatusCancelled, approvalmodel.StatusSuperseded} {
		t.Run(string(status), func(t *testing.T) {
			h := newHarness(t)
			fix := h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
			fix.approvals["appr_1"].Status = status
			h.publishResume()
			h.server.Push(genkitxtest.Turn{Text: "xong"})

			_, err := h.resume(t, tenantContext())

			require.NoError(t, err)
			require.Empty(t, h.apps.calls)
			require.Equal(t, []string{"start", "tool-output-denied"}, h.emittedTypes()[:2])
			require.JSONEq(t, `"output-denied"`, partField(t, h.stored(t).Parts, 1, "state"))
		})
	}
}

func TestResume_ApprovedCallAbortFailureModeEndsRun(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	abort := offeredFixtureSchema("sample", "create_note", appmodel.PolicyAsk, map[string]any{"type": "object", "additionalProperties": false,
		"properties": map[string]any{"title": map[string]any{"type": "string"}}})
	abort.Tool.FailureMode = appmodel.FailureModeAbort
	h.appTools.offer(abort)
	h.decisions(dec("appr_1", "call_1", true, false))
	h.apps.fail(errors.ErrAppUnavailable)

	terminal, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, "RUN_TOOL_ABORTED", terminal.(chatmodel.Error).Code)
	require.Zero(t, h.modelCalls(), "no model step after an abort")
}

func TestResume_UnreadableParkedStateFailsTheRun(t *testing.T) {
	h := newHarness(t)
	h.parkedState(t, parkedWith(toolReq("call_1", "app_sample_create_note", `{"title":"a"}`)))
	h.decisions(dec("appr_1", "call_1", true, false))
	h.store.mu.Lock()
	h.store.resume.Parked = json.RawMessage(`{"version":99,"messages":[]}`)
	h.store.mu.Unlock()

	terminal, err := h.resume(t, tenantContext())

	require.NoError(t, err)
	require.Equal(t, "INTERNAL_ERROR", terminal.(chatmodel.Error).Code)
	require.Empty(t, h.apps.calls)
	require.Zero(t, h.modelCalls())
}

// lastText is the text of the last text part of a stored message.
func lastText(t *testing.T, parts json.RawMessage) string {
	t.Helper()
	var list []map[string]any
	require.NoError(t, json.Unmarshal(parts, &list))
	for i := len(list) - 1; i >= 0; i-- {
		if list[i]["type"] == "text" {
			return list[i]["text"].(string)
		}
	}
	t.Fatal("no text part")
	return ""
}

func countMessages(s *memoryStore, id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.messages {
		if m.ID == id {
			n++
		}
	}
	return n
}

// A continuation carries no text of its own: Validate reads its decisions, not a message to measure.
func TestValidate_ContinuationNeedsNoTextButNeedsDecisions(t *testing.T) {
	svc := newHarness(t).service(t)

	require.NoError(t, svc.Validate(continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false))))
	require.ErrorIs(t, svc.Validate(continuationReq(testConversationID, "asst_1")), errors.ErrValidationFailed, "no decisions")
	require.ErrorIs(t, svc.Validate(continuationReq(testConversationID, "", dec("appr_1", "call_1", true, false))), errors.ErrValidationFailed, "no message id")
	regenerate := continuationReq(testConversationID, "asst_1", dec("appr_1", "call_1", true, false))
	regenerate.Trigger = chatmodel.TriggerRegenerate
	require.ErrorIs(t, svc.Validate(regenerate), errors.ErrValidationFailed, "only a submit continues a run")
}
