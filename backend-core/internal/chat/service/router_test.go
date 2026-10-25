package service_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const (
	fastModelRef    = "test/fast"
	defaultModelRef = "test/chat"
)

func routeAnswer(route string, confidence float64) map[string]any {
	return map[string]any{"route": map[string]any{"type": "choice", "choice": route, "confidence": confidence}}
}

// withFastRef gives chat.fast its own model name, so a request body tells which model answered.
func withFastRef(h *harness) {
	models := h.deps.Models.(fakeModels)
	fast := *models.fast
	fast.ModelRef = fastModelRef
	models.fast = &fast
	h.deps.Models = models
}

func requestModel(request genkitxtest.Request) string {
	name, _ := request.Body["model"].(string)
	return name
}

func countKind(kinds []string, kind string) int {
	return len(slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return k != kind }))
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}

func TestRouter_ConfidentSmalltalkTakesTheFastPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions), withFastRef)
	h.server.Push(genkitxtest.Turn{Text: "Chào bạn!"}, genkitxtest.Turn{Text: "Lời chào"}) // answer, then the 2b-8 title

	events := h.runAll(t, "xin chào")

	require.Equal(t, "Chào bạn!", answerText(events))
	require.Empty(t, h.server.Requests()[0].Body["tools"], "the fast path offers no tools")
	require.NotContains(t, toJSON(t, h.server.Requests()[0].Body["messages"]), "kb_search", "the fast path prompt must not ask for an unavailable tool")
	require.Contains(t, requestModel(h.server.Requests()[0]), fastModelRef, "chat.fast answers")
	require.Equal(t, 1, countKind(h.store.stepKinds(), "model"), "one model step, no tool loop")
	require.Equal(t, []string{"router", "model"}, h.store.stepKinds()[:2], "2b-8 appends a title step after a first turn")
	require.Equal(t, "smalltalk", h.store.finished[0].Route)
	require.Equal(t, fastModelRef, h.store.finished[0].ModelRef, "the run row names the model that answered")
	roles := []string{}
	for _, call := range h.llm.calls {
		roles = append(roles, call.Role)
	}
	require.Equal(t, []string{"decision", "chat.fast"}, roles[:2], "every model call, the decision included, logs llm.call")
	require.Equal(t, "typesafe/jev-1.14", h.llm.calls[0].Model)
	require.Equal(t, 1, h.llm.calls[0].Attempt)
	require.Empty(t, h.llm.calls[0].ErrorCode)
}

func TestRouter_ConfidentOutOfScopeTakesTheFastPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("out_of_scope", 0.9))
	h := newHarness(t, withRouter(decisions))
	h.server.Push(genkitxtest.Turn{Text: "Mình chỉ hỗ trợ về tổ chức này."})

	h.runAll(t, "thời tiết hôm nay?")

	require.Empty(t, h.server.Requests()[0].Body["tools"])
	require.Equal(t, "out_of_scope", h.store.finished[0].Route)
}

func TestRouter_FastPathRejectsUnsolicitedToolRequests(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions))
	h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "unexpected", Name: "kb_search", Arguments: `{"query":"hello"}`}}})

	h.runAll(t, "xin chào")

	require.Len(t, h.server.Requests(), 1, "a tool request from a tool-free model must not start a second step")
	require.Empty(t, h.tools.seen(), "the fast path never calls ragx")
	require.NotContains(t, h.store.stepKinds(), "tool")
}

func TestRouter_UnsureSmalltalkTakesTheFullPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.6))
	h := newHarness(t, withRouter(decisions))
	h.server.Push(genkitxtest.Turn{Text: "Chào."})

	h.runAll(t, "chào, cho hỏi")

	require.NotEmpty(t, h.server.Requests()[0].Body["tools"])
	require.Contains(t, toJSON(t, h.server.Requests()[0].Body["messages"]), "kb_search", "the full path retains its KB guidance")
	require.Equal(t, "smalltalk", h.store.finished[0].Route, "the guess is kept for the Inspector")
}

func TestRouter_ConfidentKBQuestionTakesTheFullPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("kb", 0.99))
	h := newHarness(t, withRouter(decisions), withFastRef)
	h.server.Push(genkitxtest.Turn{Text: "Trả lời."})

	h.runAll(t, "chính sách hoàn tiền?")

	require.NotEmpty(t, h.server.Requests()[0].Body["tools"], "only smalltalk and out_of_scope skip the tools")
	require.Equal(t, defaultModelRef, requestModel(h.server.Requests()[0]))
	require.Equal(t, "kb", h.store.finished[0].Route)
}

func TestRouter_TheDecisionSeesTheQuestionTheAgentAndTheKB(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("kb", 0.99))
	h := newHarness(t, withRouter(decisions))
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	h.runAll(t, "chính sách hoàn tiền?")

	require.Len(t, decisions.Requests(), 1)
	request := decisions.Requests()[0]
	body := toJSON(t, request.Body)
	require.Contains(t, body, "chính sách hoàn tiền?")
	require.Contains(t, body, "Chính sách", "the KB name")
	require.Contains(t, body, "Trả lời ngắn gọn.", "the Agent's instructions")
	require.NotContains(t, body, testRequestID, "X-Request-Id never reaches a provider")
	require.Empty(t, request.Header.Get("X-Request-Id"))
}

func TestRouter_KillSwitchNeverCallsTheDecider(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.99))
	h := newHarness(t, withRouter(decisions), func(h *harness) { h.deps.Config.RouterEnabled = false })
	h.server.Push(genkitxtest.Turn{Text: "Chào."})

	h.runAll(t, "xin chào")

	require.Empty(t, decisions.Requests())
	require.NotEmpty(t, h.server.Requests()[0].Body["tools"])
	require.NotContains(t, h.store.stepKinds(), "router")
	require.Empty(t, h.store.finished[0].Route)
}

// Index Review Focus #5.
func TestRouter_FailureTakesFullPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t)
	decisions.Fail(503)
	h := newHarness(t, withRouter(decisions))
	h.server.Push(genkitxtest.Turn{Text: "Trả lời đầy đủ."}, genkitxtest.Turn{Text: "Câu hỏi"}) // answer, then the 2b-8 title

	events := h.runAll(t, "xin chào")

	require.Equal(t, "Trả lời đầy đủ.", answerText(events))
	require.NotEmpty(t, h.server.Requests()[0].Body["tools"])
	require.Equal(t, "completed", string(h.store.finished[0].Status))
	require.Equal(t, "error", string(h.store.steps[0].Outcome))
	require.Equal(t, "router", string(h.store.steps[0].Kind))
	require.Equal(t, "PROVIDER_UNAVAILABLE", h.store.steps[0].ErrorCode)
	require.Equal(t, "PROVIDER_UNAVAILABLE", h.llm.calls[0].ErrorCode, "the failed decision still logs llm.call")
	require.Empty(t, h.store.finished[0].Route, "no verdict, no route")
	require.JSONEq(t, `{}`, string(h.store.steps[0].Detail), "an errored router has no verdict, so its detail holds no route or confidence")
}

func TestRouter_SlowDeciderTimesOutAndTakesTheFullPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.99))
	decisions.Hold(5 * time.Second)
	h := newHarness(t, withRouter(decisions), func(h *harness) { h.deps.DecisionTimeout = 150 * time.Millisecond })
	h.server.Push(genkitxtest.Turn{Text: "Trả lời đầy đủ."})
	started := time.Now()

	events := h.runAll(t, "xin chào")

	require.Less(t, time.Since(started), 3*time.Second, "DecisionTimeout bounds the decision")
	require.Equal(t, "Trả lời đầy đủ.", answerText(events))
	require.NotEmpty(t, h.server.Requests()[0].Body["tools"])
	require.Equal(t, "completed", string(h.store.finished[0].Status), "a slow decider never fails the turn")
	require.Equal(t, "DEPENDENCY_TIMEOUT", h.store.steps[0].ErrorCode)
}

// R16: on the chat.fast fallback the router is skipped; uncalibrated confidence never takes the fast path.
func TestRouter_FallbackDeciderSkipsTheRouter(t *testing.T) {
	h := newHarness(t, withRouter(nil))
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	h.runAll(t, "xin chào")

	require.NotEmpty(t, h.server.Requests()[0].Body["tools"], "the first chat request is the full path")
	require.NotContains(t, h.store.stepKinds(), "router")
	for _, call := range h.llm.calls {
		require.NotEqual(t, "decision", call.Role, "the skipped router makes no model call")
	}
}

// A chat.fast model can advertise both capabilities; its fallback provenance still makes its confidence uncalibrated.
func TestRouter_DualCapabilityFastFallbackSkipsTheRouter(t *testing.T) {
	h := newHarness(t, withRouter(nil), func(h *harness) {
		models := h.deps.Models.(fakeModels)
		fast := *models.fast
		fast.Capabilities = append(fast.Capabilities, llmmodel.CapabilityDecision)
		models.fast = &fast
		h.deps.Models = models
	})
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	h.runAll(t, "xin chào")

	require.NotEmpty(t, h.server.Requests()[0].Body["tools"])
	require.NotContains(t, h.store.stepKinds(), "router")
	for _, call := range h.llm.calls {
		require.NotEqual(t, "decision", call.Role)
	}
}

func TestRouter_NoDecisionAndNoFastModelTakesTheFullPath(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		h.deps.Config.RouterEnabled = true
		h.deps.DecisionTimeout = time.Second
	})
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	h.runAll(t, "xin chào")

	require.NotEmpty(t, h.server.Requests()[0].Body["tools"])
	require.NotContains(t, h.store.stepKinds(), "router")
}

// The loop's Stop checks still hold on the fast path: a Stop pending at the first check cancels the run before any
// model is called, the decision included.
func TestRouter_StopPendingBeforeTheDecisionCancelsTheRun(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions))
	h.control.stopAfter = 1
	h.server.Push(genkitxtest.Turn{Text: "không được gọi"})

	terminal, err := h.execute(t, context.Background(), "xin chào")

	require.NoError(t, err)
	require.Equal(t, model.Finish{Cancelled: true}, terminal)
	require.Empty(t, decisions.Requests(), "no decision after the stop")
	require.Empty(t, h.server.Requests(), "no model call after the stop")
	require.Equal(t, convmodel.RunStatusCancelled, h.store.finished[0].Status)
}

// The stop key is checked again after the decision, before the fast model is called.
func TestRouter_StopAfterTheDecisionNeverCallsTheFastModel(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions))
	h.control.stopAfter = 2 // checks: before the decision, before the first model step
	h.server.Push(genkitxtest.Turn{Text: "không được gọi"})

	terminal, err := h.execute(t, context.Background(), "xin chào")

	require.NoError(t, err)
	require.Equal(t, model.Finish{Cancelled: true}, terminal)
	require.Len(t, decisions.Requests(), 1)
	require.Empty(t, h.server.Requests())
	require.Equal(t, []string{"router"}, h.store.stepKinds())
	require.Equal(t, convmodel.RunStatusCancelled, h.store.finished[0].Status)
}

// A Stop that arrives while the decision is in flight aborts it at once; the router step is CANCELLED.
func TestRouter_StopDuringTheDecisionCancelsAtOnce(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	decisions.Hold(10 * time.Second)
	h := newHarness(t, withRouter(decisions))
	h.server.Push(genkitxtest.Turn{Text: "không được gọi"})
	go func() {
		time.Sleep(200 * time.Millisecond)
		h.control.fire()
	}()
	started := time.Now()

	terminal, err := h.execute(t, context.Background(), "xin chào")

	require.NoError(t, err)
	require.Equal(t, model.Finish{Cancelled: true}, terminal)
	require.Less(t, time.Since(started), 5*time.Second)
	require.Empty(t, h.server.Requests())
	require.Equal(t, convmodel.RunStatusCancelled, h.store.finished[0].Status)
	require.Equal(t, "CANCELLED", h.store.steps[0].ErrorCode)
}

func TestRouter_LostLeaseOnTheRouterStepWritesNothingMore(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions))
	h.store.stepErr = func(convmodel.RunStep) error { return errors.ErrRunLeaseLost }
	h.server.Push(genkitxtest.Turn{Text: "không được gọi"})

	terminal, err := h.execute(t, context.Background(), "xin chào")

	require.Nil(t, terminal)
	require.ErrorIs(t, err, errors.ErrRunLeaseLost)
	require.Empty(t, h.server.Requests(), "a stale executor starts no model call")
	require.Zero(t, h.store.finishes)
}

// Coordinator ruling (2b-7): a steer can change the intent the router judged, so the first applied steer upgrades a
// fast-path run to the full path (chat.default, the Agent's tools) without asking the router again.
func TestRouter_SteerBeforeTheFirstStepTakesTheFullPath(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions), withFastRef)
	h.control.queueSteer(true, "thực ra cho hỏi giá gói Pro")
	h.server.Push(genkitxtest.Turn{Text: "Gói Pro 500k."})

	events := h.runAll(t, "xin chào")

	require.Equal(t, "Gói Pro 500k.", answerText(events))
	first := h.server.Requests()[0]
	require.NotEmpty(t, first.Body["tools"], "the steer takes the run off the fast path")
	require.Contains(t, toJSON(t, first.Body["messages"]), "kb_search", "the full prompt returns with the tools")
	require.Equal(t, defaultModelRef, requestModel(first))
	require.Equal(t, "thực ra cho hỏi giá gói Pro", lastUserText(t, first))
	require.Len(t, decisions.Requests(), 1, "the router is not asked again")
	require.Equal(t, defaultModelRef, h.store.finished[0].ModelRef)
	require.Equal(t, "smalltalk", h.store.finished[0].Route, "the router's verdict stays for the Inspector")
}

func TestRouter_SteerAfterAFastAnswerTakesOneFullStep(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions), withFastRef)
	// The hold keeps the fast answer in flight until the steer is queued, so the last look finds it.
	h.server.Push(genkitxtest.Turn{Text: "Chào bạn!", Hold: 200 * time.Millisecond}, genkitxtest.Turn{Text: "Gói Pro 500k."})
	go func() {
		for len(h.server.Requests()) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		h.control.queueSteer(false, "thực ra cho hỏi giá gói Pro") // found by the last look, no wake
	}()

	events := h.runAll(t, "xin chào")

	requests := h.server.Requests()
	require.Equal(t, 2, countKind(h.store.stepKinds(), "model"), "the fast step and one full step")
	require.Empty(t, requests[0].Body["tools"])
	require.NotContains(t, toJSON(t, requests[0].Body["messages"]), "kb_search")
	require.Equal(t, fastModelRef, requestModel(requests[0]))
	require.NotEmpty(t, requests[1].Body["tools"], "the steered step is the full path")
	require.Contains(t, toJSON(t, requests[1].Body["messages"]), "kb_search")
	require.Equal(t, defaultModelRef, requestModel(requests[1]))
	require.Contains(t, answerText(events), "Gói Pro 500k.")
	require.Len(t, eventsOf[model.Steer](events), 1)
}

// The context window the UI meter and O1 measure is chat.default's, also when chat.fast answered.
func TestRouter_FastPathUsageReportsTheDefaultModelsWindow(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := newHarness(t, withRouter(decisions), func(h *harness) {
		const defaultWindow, fastWindow = 200000, 32000
		models := h.deps.Models.(fakeModels)
		models.chat.ContextWindow = new(int)
		*models.chat.ContextWindow = defaultWindow
		fast := *models.fast
		fast.ContextWindow = new(int)
		*fast.ContextWindow = fastWindow
		models.fast = &fast
		h.deps.Models = models
	})
	h.server.Push(genkitxtest.Turn{Text: "Chào bạn!"})

	events := h.runAll(t, "xin chào")

	usage := eventsOf[model.Usage](events)
	require.Len(t, usage, 1)
	require.Equal(t, 200000, usage[0].ContextWindow)
}
