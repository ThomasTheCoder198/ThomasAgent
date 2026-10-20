package service_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// userTexts are the texts of the user messages a request carried, in order. Genkit sends a user message's content as
// a list of typed parts, not a string.
func userTexts(request genkitxtest.Request) []string {
	var texts []string
	for _, m := range request.Body["messages"].([]any) {
		message := m.(map[string]any)
		if message["role"] != "user" {
			continue
		}
		switch content := message["content"].(type) {
		case string:
			texts = append(texts, content)
		case []any:
			for _, p := range content {
				if part, ok := p.(map[string]any); ok && part["type"] == "text" {
					texts = append(texts, part["text"].(string))
				}
			}
		}
	}
	return texts
}

func lastUserText(t *testing.T, request genkitxtest.Request) string {
	t.Helper()
	texts := userTexts(request)
	require.NotEmpty(t, texts)
	return texts[len(texts)-1]
}

func TestLoop_SteerBetweenStepsReachesTheModel(t *testing.T) {
	h := newHarness(t)
	h.control.queueSteer(true, "chỉ cần bảng giá")
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "giá")}},
		genkitxtest.Turn{Text: "Bảng giá [1]."},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, "Pro 500k"}), nil
	}

	events := h.runAll(t, "giá các gói?")

	steers := eventsOf[model.Steer](events)
	require.Len(t, steers, 1)
	require.Equal(t, "chỉ cần bảng giá", steers[0].Text)
	require.Equal(t, "chỉ cần bảng giá", lastUserText(t, h.server.Requests()[0]),
		"a steer woken before the first step goes into the first request")
	require.Contains(t, string(h.store.assistant[0].Parts), `"data-steer"`)
	require.Equal(t, []string{"model", "tool", "model"}, h.store.stepKinds(), "a steer adds no step of its own")
}

// A steer that arrives while a tool runs is woken, so the next model step carries it.
func TestLoop_SteerDuringAToolReachesTheNextStep(t *testing.T) {
	h := newHarness(t)
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "giá")}},
		genkitxtest.Turn{Text: "Bảng giá [1]."},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		h.control.queueSteer(true, "chỉ gói Pro")
		return searchData(false, chunkSpec{"c-1", 1, "Pro 500k"}), nil
	}

	events := h.runAll(t, "giá các gói?")

	requests := h.server.Requests()
	require.Len(t, requests, 2)
	require.Equal(t, "giá các gói?", lastUserText(t, requests[0]), "the first step never saw it")
	require.Equal(t, "chỉ gói Pro", lastUserText(t, requests[1]))
	require.Len(t, eventsOf[model.Steer](events), 1)
}

// B2-10: a steer that arrives after the answer started gets one more step.
func TestLoop_SteerAfterAnswerTakesOneMoreStep(t *testing.T) {
	h := newHarness(t)
	h.control.queueSteer(false, "ngắn hơn")
	h.server.Push(genkitxtest.Turn{Text: "Một câu trả lời dài."}, genkitxtest.Turn{Text: "Ngắn."})

	events := h.runAll(t, "giải thích")

	require.Len(t, h.server.Requests(), 2)
	require.Equal(t, "ngắn hơn", lastUserText(t, h.server.Requests()[1]))
	require.Equal(t, "Một câu trả lời dài.Ngắn.", answerText(events))
	require.Len(t, eventsOf[model.Steer](events), 1)
}

func TestLoop_NoSteerWaitingMeansNoExtraStepAndNoDrainBetweenSteps(t *testing.T) {
	h := newHarness(t)
	h.server.Push(genkitxtest.Turn{Text: "Xong."})

	h.runAll(t, "chào")

	require.Len(t, h.server.Requests(), 1)
	require.Equal(t, 1, h.control.drainCount(), "only the last look drains: without a wake there is nothing to fetch between steps")
}

// Steer is best effort: Redis failing to drain never fails a run.
func TestLoop_SteerDrainFailureNeverFailsTheRun(t *testing.T) {
	h := newHarness(t)
	h.control.drainErr = errors.ErrRagxUnavailable
	h.control.queueSteer(true, "không đọc được")
	h.server.Push(genkitxtest.Turn{Text: "Vẫn trả lời."})

	events := h.runAll(t, "chào")

	require.Equal(t, "Vẫn trả lời.", answerText(events))
	require.IsType(t, model.Finish{}, events[len(events)-1])
	require.Empty(t, eventsOf[model.Steer](events))
	require.Equal(t, convmodel.RunStatusCompleted, h.store.finished[0].Status)
}

// The last look must not spend a text the run has no step left for.
func TestLoop_SteerIsNotDrainedWhenNoStepIsLeft(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.deps.Config.MaxSteps = 1 })
	h.control.queueSteer(false, "quá muộn")
	h.server.Push(genkitxtest.Turn{Text: "Một bước."})

	events := h.runAll(t, "chào")

	require.IsType(t, model.Finish{}, events[len(events)-1], "a complete answer is never failed for a late steer")
	require.Len(t, h.server.Requests(), 1)
	require.Empty(t, eventsOf[model.Steer](events))
	h.control.mu.Lock()
	defer h.control.mu.Unlock()
	require.Equal(t, []string{"quá muộn"}, h.control.steerTexts, "the text stays queued (it expires with the run)")
}

func TestLoop_SteeredTextsAreOneUserTurnEach(t *testing.T) {
	h := newHarness(t)
	h.control.queueSteer(true, "một", "hai")
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "chào")

	steers := eventsOf[model.Steer](events)
	require.Len(t, steers, 2)
	require.Equal(t, []string{"một", "hai"}, []string{steers[0].Text, steers[1].Text}, "oldest first")
	require.Equal(t, []string{"chào", "một", "hai"}, userTexts(h.server.Requests()[0]))
}
