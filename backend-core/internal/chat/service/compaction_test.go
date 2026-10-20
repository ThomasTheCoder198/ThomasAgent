package service_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const (
	existingTitle = "Hội thoại cũ"
	summaryText   = "Tóm tắt: câu 1 đến 3 đã được trả lời."
)

// withWindow gives the chat model a reported context window (R18).
func withWindow(window int) func(*harness) {
	return func(h *harness) {
		models := h.deps.Models.(fakeModels)
		models.chat.ContextWindow = &window
		h.deps.Models = models
	}
}

// chatInput splits a chat request into its system prompt and the rest of the messages, printed.
func chatInput(request genkitxtest.Request) (string, string) {
	messages := request.Body["messages"].([]any)
	system, _ := messages[0].(map[string]any)["content"].(string)
	return system, fmt.Sprint(messages[1:])
}

// O1 + R18: 750 ≥ 0.7 × 1000. Six old turns plus the current one, keep 4: turns 1–3 (seq 1–6) are folded.
func TestCompaction_FoldsOlderTurnsAtTheRatio(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000))
	seedConversation(h, existingTitle, 6, 750)
	h.server.Push(genkitxtest.Turn{Text: summaryText}, genkitxtest.Turn{Text: "Trả lời câu 7."})

	events := h.runAll(t, "câu 7")

	require.Equal(t, []model.Compaction{{SummarizedTurns: 3}}, eventsOf[model.Compaction](events))
	require.Equal(t, summaryText, h.store.summary)
	require.Equal(t, int64(6), h.store.summaryThrough)
	require.Equal(t, "compaction", h.store.stepKinds()[0])
	summaryRequest := fmt.Sprint(h.server.Requests()[0].Body["messages"])
	require.Contains(t, summaryRequest, "câu 1")
	require.Contains(t, summaryRequest, "đáp 3")
	require.NotContains(t, summaryRequest, "câu 4")
	system, rest := chatInput(h.server.Requests()[1])
	require.Contains(t, system, summaryText, "the summary rides in the system prompt")
	require.NotContains(t, rest, "đáp 3")
	require.Contains(t, rest, "câu 4")
	require.Contains(t, string(h.store.assistant[0].Parts), `"data-compaction"`)
}

// Codex review #5: turns older than the loaded window are folded too, a page at a time, oldest first. History 3
// turns (6 messages a page), keep 2: the window is seq 8–13, the cut is seq 10, so seq 1–10 (turns 1–5) fold in
// two pages and nothing before the kept turns is lost.
func TestCompaction_FoldsTurnsBeyondTheHistoryWindow(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000), func(h *harness) {
		h.deps.Config.HistoryTurns, h.deps.Config.CompactionKeepTurns = 3, 2
	})
	seedConversation(h, existingTitle, 6, 750)
	h.server.Push(genkitxtest.Turn{Text: "Tóm tắt 1–3."}, genkitxtest.Turn{Text: summaryText}, genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "câu 7")

	require.Equal(t, []model.Compaction{{SummarizedTurns: 5}}, eventsOf[model.Compaction](events))
	require.Equal(t, int64(10), h.store.summaryThrough)
	require.Equal(t, summaryText, h.store.summary)
	first := fmt.Sprint(h.server.Requests()[0].Body["messages"])
	require.Contains(t, first, "câu 1", "the oldest turn is folded although it was never in the window")
	require.NotContains(t, first, "câu 4")
	second := fmt.Sprint(h.server.Requests()[1].Body["messages"])
	require.Contains(t, second, "Tóm tắt 1–3.", "each page folds into the running summary")
	require.Contains(t, second, "câu 5")
	_, rest := chatInput(h.server.Requests()[2])
	require.NotContains(t, rest, "đáp 5")
	require.Contains(t, rest, "câu 6")
}

// The page cap bounds one compaction; throughSeq stays contiguous so a later turn continues.
func TestCompaction_StopsAtMaxPagesWithContiguousSummary(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000), func(h *harness) {
		h.deps.Config.HistoryTurns, h.deps.Config.CompactionKeepTurns, h.deps.Config.CompactionMaxPages = 3, 2, 1
	})
	seedConversation(h, existingTitle, 6, 750)
	h.server.Push(genkitxtest.Turn{Text: summaryText}, genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "câu 7")

	require.Equal(t, []model.Compaction{{SummarizedTurns: 3}}, eventsOf[model.Compaction](events))
	require.Equal(t, int64(6), h.store.summaryThrough)
}

// Codex round 2 #1: more than CompactionMaxPages × pageSize unsummarized messages. History 2 turns (4 messages a
// page), keep 2, cap 1: the window is seq 10–13, the cut is seq 10, one page folds seq 1–4, and seq 5–9 are neither
// summarized nor loaded. The answer's prompt says so; the next turn folds on although the ratio is not reached.
func TestCompaction_PageCapMarksPartialContextAndNextTurnFoldsOn(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000), func(h *harness) {
		h.deps.Config.HistoryTurns, h.deps.Config.CompactionKeepTurns, h.deps.Config.CompactionMaxPages = 2, 2, 1
	})
	seedConversation(h, existingTitle, 6, 750)
	h.server.Push(genkitxtest.Turn{Text: summaryText}, genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "câu 7")

	require.Equal(t, []model.Compaction{{SummarizedTurns: 2}}, eventsOf[model.Compaction](events))
	require.Equal(t, int64(4), h.store.summaryThrough)
	system, rest := chatInput(h.server.Requests()[1])
	require.Contains(t, system, summaryText, "the partial summary still rides in the system prompt")
	require.Contains(t, system, service.SummaryPartialNote, "the model is told its view of the conversation has a gap")
	require.NotContains(t, rest, "câu 3", "the gap is neither summarized nor loaded")

	h.store.mu.Lock()
	h.store.peak = 0 // far below the ratio: only the backlog triggers the next fold
	h.store.mu.Unlock()
	h.server.Push(genkitxtest.Turn{Text: "Tóm tắt 1–4."}, genkitxtest.Turn{Text: "ok"})

	h.sink.forget() // the first run's events are not the second run's

	events = h.runAll(t, "câu 8")

	require.Len(t, eventsOf[model.Compaction](events), 1)
	require.Equal(t, int64(8), h.store.summaryThrough, "the next turn folds seq 5–8 from summary_through_seq")
	next := fmt.Sprint(h.server.Requests()[2].Body["messages"])
	require.Contains(t, next, summaryText, "the fold continues from the stored summary")
	require.Contains(t, next, "câu 3")
}

// R18: no window on the model → CORE_CHAT_DEFAULT_CONTEXT_WINDOW (128000); 1000 is far below 70 %.
func TestCompaction_BelowTheRatioKeepsHistory(t *testing.T) {
	h := newHarness(t, withFast)
	seedConversation(h, existingTitle, 6, 1000)
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "câu 7")

	require.Empty(t, eventsOf[model.Compaction](events))
	require.Len(t, h.server.Requests(), 1)
	_, rest := chatInput(h.server.Requests()[0])
	require.Contains(t, rest, "câu 1")
}

// B2-13: without chat.fast compaction is skipped and the turn still answers.
func TestCompaction_WithoutFastModelIsSkipped(t *testing.T) {
	h := newHarness(t)
	seedConversation(h, existingTitle, 6, 200000)
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "câu 7")

	require.Empty(t, eventsOf[model.Compaction](events))
	require.NotContains(t, h.store.stepKinds(), "compaction")
	require.Equal(t, "completed", string(h.store.finished[0].Status))
}

func TestCompaction_FailureKeepsFullHistory(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000))
	seedConversation(h, existingTitle, 6, 750)
	h.server.Push(genkitxtest.Turn{Status: 500}, genkitxtest.Turn{Text: "ok"})

	events := h.runAll(t, "câu 7")

	require.Empty(t, eventsOf[model.Compaction](events))
	require.Empty(t, h.store.summary)
	require.Equal(t, "error", stepOutcome(h, "compaction"))
	_, rest := chatInput(h.server.Requests()[1])
	require.Contains(t, rest, "câu 1")
	require.IsType(t, model.Finish{}, events[len(events)-1])
}
