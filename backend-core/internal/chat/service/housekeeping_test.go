package service_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

// A Stop that lands before a housekeeping call keeps that call from starting (dispatch 2b-8: no compaction, citation
// check or title after a Stop). The checks counted below are the loop's: one before each model step, one before a tool
// batch; the housekeeping gate is the next one.

func TestHousekeeping_StopBeforeCompactionRunsNoSummaryCall(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000))
	seedConversation(h, existingTitle, 6, 750)
	h.control.stopAfter = 1

	h.seed("câu 7")
	terminal, err := h.service(t).Execute(t.Context(), h.input())

	require.NoError(t, err)
	require.NotNil(t, terminal)
	require.Empty(t, h.server.Requests(), "neither a summary nor an answer call is made after a Stop")
	require.Empty(t, h.store.summary)
	require.NotContains(t, h.store.stepKinds(), "compaction")
	require.Equal(t, "cancelled", string(h.store.finished[0].Status))
}

func TestHousekeeping_StopBeforeTheCitationCheckRunsNoDecision(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.1))
	h := newHarness(t, withCitationCheck(decisions))
	h.control.stopAfter = 4 // step 1, tool batch, step 2, then the citation gate

	events := citedRun(t, h, "Được hoàn tiền trong 7 ngày [1].")

	require.Empty(t, decisions.Requests())
	require.NotContains(t, h.store.stepKinds(), "citation_check")
	require.NotContains(t, string(h.store.assistant[0].Parts), `"data-citations"`)
	require.Equal(t, "completed", string(h.store.finished[0].Status), "the answer was complete before the Stop")
	require.Equal(t, "Được hoàn tiền trong 7 ngày [1].", answerText(events))
}

func TestHousekeeping_StopBeforeTheTitleKeepsTheConversationUntitled(t *testing.T) {
	h := newHarness(t, withFast)
	h.control.stopAfter = 2 // the loop's one check, then the title gate
	h.server.Push(genkitxtest.Turn{Text: "ok"}, genkitxtest.Turn{Text: "Tiêu đề"})

	h.runAll(t, titleQuestion)

	require.Len(t, h.server.Requests(), 1, "no title call after a Stop")
	require.Empty(t, h.store.title, "the next completed turn names the conversation (R13)")
	require.NotContains(t, h.store.stepKinds(), "title")
}

// Owner decision 2026-10-20: a housekeeping model call has its own CORE_CHAT_HOUSEKEEPING_TIMEOUT. One that runs out
// is skipped; it never turns an already complete answer into a failed run.

const housekeepingTimeoutForTest = 150 * time.Millisecond

func withHousekeepingTimeout(h *harness) {
	h.deps.Config.HousekeepingTimeout = housekeepingTimeoutForTest
}

func fastCall(t *testing.T, h *harness) calllog.LLMCall {
	t.Helper()
	for _, call := range h.llm.calls {
		if call.Role == string(llmmodel.RoleChatFast) {
			return call
		}
	}
	require.Fail(t, "no chat.fast llm.call was logged")
	return calllog.LLMCall{}
}

func TestHousekeeping_ASlowTitleCallIsSkippedAndTheAnswerStaysCompleted(t *testing.T) {
	h := newHarness(t, withFast, withHousekeepingTimeout)
	h.server.Push(genkitxtest.Turn{Text: "ok"}, genkitxtest.Turn{Text: "Tiêu đề", Hold: 5 * time.Second})
	started := time.Now()

	events := h.runAll(t, titleQuestion)

	require.Less(t, time.Since(started), 3*time.Second, "the title call is bounded by the housekeeping timeout")
	require.Equal(t, "completed", string(h.store.finished[0].Status))
	require.Equal(t, "ok", answerText(events))
	require.NotEqual(t, "Tiêu đề", h.store.title, "no model title is written")
	call := fastCall(t, h)
	require.Equal(t, string(errors.CodeDependencyTimeout), call.ErrorCode)
	require.Positive(t, call.Duration)
	require.Equal(t, "error", stepOutcome(h, "title"))
}

func TestHousekeeping_ASlowSummaryIsSkippedAndTheNextRunStillWorks(t *testing.T) {
	h := newHarness(t, withFast, withWindow(1000), withHousekeepingTimeout)
	seedConversation(h, existingTitle, 6, 750)
	h.server.Push(genkitxtest.Turn{Text: summaryText, Hold: 5 * time.Second}, genkitxtest.Turn{Text: "Trả lời câu 7."})

	events := h.runAll(t, "câu 7")

	require.Equal(t, "completed", string(h.store.finished[0].Status))
	require.Equal(t, "Trả lời câu 7.", answerText(events))
	require.Empty(t, h.store.summary, "no partial summary is saved")
	require.Equal(t, int64(0), h.store.summaryThrough)
	require.Equal(t, string(errors.CodeDependencyTimeout), fastCall(t, h).ErrorCode)

	h.server.Push(genkitxtest.Turn{Text: summaryText}, genkitxtest.Turn{Text: "Trả lời câu 8."})
	h.run.ID = uuid.New()
	h.sink.events = nil
	events = h.runAll(t, "câu 8")
	require.Equal(t, "Trả lời câu 8.", answerText(events))
	require.Equal(t, summaryText, h.store.summary, "the next run compacts normally")
}

func TestHousekeeping_AStopDuringTheTitleCallStillCancels(t *testing.T) {
	h := newHarness(t, withFast, func(h *harness) { h.deps.Config.HousekeepingTimeout = time.Minute })
	h.server.Push(genkitxtest.Turn{Text: "ok"}, genkitxtest.Turn{Text: "Tiêu đề", Hold: 10 * time.Second})
	go func() {
		time.Sleep(400 * time.Millisecond)
		h.control.fire()
	}()
	started := time.Now()

	h.runAll(t, titleQuestion)

	require.Less(t, time.Since(started), 5*time.Second, "Stop cancels the housekeeping call, not its timeout")
	require.Equal(t, "CANCELLED", fastCall(t, h).ErrorCode)
}
