package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	flaggedAnswer     = "Được hoàn tiền trong 7 ngày [1]."
	regeneratedAnswer = "Hoàn tiền trong 7 ngày [1]."
	regenerateLabel   = "Một số câu trong bản trả lời trước chưa được bằng chứng đỡ"
)

func answerRefund(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
	return searchData(false, chunkSpec{"c-1", 1, refundEvidence}, chunkSpec{"c-2", 2, feeEvidence}), nil
}

func tenantContext() context.Context { return tenant.WithID(context.Background(), testOrgID) }

// withRegenerate turns M6 measure 4 on or off (it ships off) with its default ceiling of one attempt.
func withRegenerate(on bool) func(*harness) {
	return func(h *harness) {
		h.deps.Config.CitationRegenerateEnabled = on
		h.deps.Config.CitationRegenerateMax = 1
	}
}

// regenerateHarness is the usual set-up: the citation check on, regeneration on, and the check flags the one pair first
// (0.2 is under CitationFlagBelow) and clears it on the re-check (0.9).
func regenerateHarness(t *testing.T, recheck float64, configure ...func(*harness)) (*harness, *genkitxtest.DecisionsServer) {
	t.Helper()
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.2), noul(recheck))
	h := newHarness(t, append([]func(*harness){withCitationCheck(decisions), withRegenerate(true)}, configure...)...)
	return h, decisions
}

// regenerateRun is citedRun with the regeneration reply queued behind the answer.
func regenerateRun(t *testing.T, h *harness, reply genkitxtest.Turn) []model.Event {
	t.Helper()
	h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}}, genkitxtest.Turn{Text: flaggedAnswer}, reply)
	h.tools.answer = answerRefund
	return h.runAll(t, "Chính sách hoàn tiền?")
}

// storedText is the text parts of the stored assistant message, joined.
func storedText(t *testing.T, h *harness) string {
	t.Helper()
	require.NotEmpty(t, h.store.assistant, "the run stored an assistant message")
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	require.NoError(t, json.Unmarshal(h.store.assistant[0].Parts, &parts))
	var b strings.Builder
	for _, part := range parts {
		if part.Type == "text" {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

// modelSteps is the stored model steps in order.
func modelSteps(h *harness) []convmodel.RunStep {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	var out []convmodel.RunStep
	for _, step := range h.store.steps {
		if step.Kind == convmodel.StepKindModel {
			out = append(out, step)
		}
	}
	return out
}

func TestRegenerate_AppendsAPartAndKeepsTheOriginalAnswer(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)

	events := regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	require.Equal(t, flaggedAnswer, answerText(events), "the flagged answer streamed as it was")
	require.Equal(t, flaggedAnswer, storedText(t, h), "and is stored untouched")
	regenerated := eventsOf[model.CitationRegenerated](events)
	require.Equal(t, []model.CitationRegenerated{{Text: regeneratedAnswer, FlagsBefore: 1, FlagsAfter: 0}}, regenerated)
	require.Contains(t, string(h.store.assistant[0].Parts), `"data-citation-regenerated"`)
	require.Equal(t, "completed", string(h.store.finished[0].Status))
}

func TestRegenerate_AsksOnceWithTheFlaggedClaimsTheEvidenceAndNoTools(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)

	regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	requests := h.server.Requests()
	require.Len(t, requests, 3, "search, answer, one regeneration")
	asked := toJSON(t, requests[2].Body["messages"])
	for _, want := range []string{regenerateLabel, "Được hoàn tiền trong 7 ngày.", flaggedAnswer, refundEvidence, feeEvidence} {
		require.Contains(t, asked, want)
	}
	require.NotContains(t, requests[2].Body, "tools", "zero tools are offered to the regeneration call")
	require.Contains(t, toJSON(t, requests[2].Body["messages"]), "Trả lời ngắn gọn.", "the Agent's own instructions still apply")
}

func TestRegenerate_NoFlagsNoCall(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions), withRegenerate(true))

	events := citedRun(t, h, flaggedAnswer)

	require.Len(t, h.server.Requests(), 2)
	require.Empty(t, eventsOf[model.CitationRegenerated](events))
}

func TestRegenerate_DisabledNoCall(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.2))
	h := newHarness(t, withCitationCheck(decisions), withRegenerate(false))

	events := citedRun(t, h, flaggedAnswer)

	require.Len(t, eventsOf[model.CitationFlags](events), 1, "the flag is still shown, as today")
	require.Len(t, h.server.Requests(), 2)
	require.Empty(t, eventsOf[model.CitationRegenerated](events))
}

func TestRegenerate_StopsAtTheMaxAndNeverLoops(t *testing.T) {
	h, decisions := regenerateHarness(t, 0.3, withRegenerateMax(1))

	events := regenerateRun(t, h, genkitxtest.Turn{Text: "vẫn sai [1]."})

	require.Len(t, h.server.Requests(), 3, "the regenerated answer is still flagged: exactly one regeneration, no second")
	require.Len(t, decisions.Requests(), 2, "one check and one re-check")
	require.Equal(t, 1, eventsOf[model.CitationRegenerated](events)[0].FlagsAfter)
}

func TestRegenerate_AMaxOfZeroMakesNoCall(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9, withRegenerateMax(0))

	events := regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	require.Len(t, h.server.Requests(), 2)
	require.Empty(t, eventsOf[model.CitationRegenerated](events))
}

func withRegenerateMax(limit int) func(*harness) {
	return func(h *harness) { h.deps.Config.CitationRegenerateMax = limit }
}

// Review Focus 4: no regeneration after a Stop, with a lost lease or at the run cap, and the flagged answer is kept.
func TestRegenerate_SkippedWhenTheRunIsStopped(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)
	h.control.stopAfter = 5 // step 1, tool batch, step 2, the citation gate, then the regeneration gate

	events := regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	require.Len(t, h.server.Requests(), 2, "no regeneration after a Stop")
	require.Empty(t, eventsOf[model.CitationRegenerated](events))
	require.Equal(t, flaggedAnswer, storedText(t, h), "the flagged answer is stored intact")
}

func TestRegenerate_SkippedWhenTheRunCapIsReached(t *testing.T) {
	budget := &fakeBudget{cap: 0.02}
	h, decisions := regenerateHarness(t, 0.9, withFakeLedger(t, nil), withRunCap(budget))
	decisions.ReportCost(0.02) // the citation check itself takes the run to the cap
	cheap := 0.005

	h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}, Cost: &cheap},
		genkitxtest.Turn{Text: flaggedAnswer, Cost: &cheap}, genkitxtest.Turn{Text: regeneratedAnswer})
	h.tools.answer = answerRefund
	events := h.runAll(t, "Chính sách hoàn tiền?")

	require.Len(t, eventsOf[model.CitationFlags](events), 1, "the check ran and flagged")
	require.Len(t, h.server.Requests(), 2, "no regeneration at the run cap")
	require.Equal(t, flaggedAnswer, storedText(t, h))
}

func TestRegenerate_SkippedWhenTheLeaseIsLost(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)
	h.store.stepErr = func(step convmodel.RunStep) error {
		if step.Kind == convmodel.StepKindCitationCheck {
			return errors.ErrRunLeaseLost
		}
		return nil
	}
	h.server.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}}, genkitxtest.Turn{Text: flaggedAnswer},
		genkitxtest.Turn{Text: regeneratedAnswer})
	h.tools.answer = answerRefund

	_, err := h.execute(t, tenantContext(), "Chính sách hoàn tiền?")

	require.ErrorIs(t, err, errors.ErrRunLeaseLost)
	require.Len(t, h.server.Requests(), 2, "no regeneration once the lease is lost")
}

func TestRegenerate_ModelFailureKeepsTheFlaggedAnswerAndTheRunCompleted(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)

	events := regenerateRun(t, h, genkitxtest.Turn{Status: 400})

	require.Equal(t, convmodel.RunStatusCompleted, h.store.finished[0].Status)
	require.Equal(t, flaggedAnswer, storedText(t, h))
	require.Empty(t, eventsOf[model.CitationRegenerated](events), "no regenerated part on a failure")
	steps := modelSteps(h)
	require.Equal(t, convmodel.StepOutcomeError, steps[len(steps)-1].Outcome)
	require.IsType(t, model.Finish{}, events[len(events)-1])
}

func TestRegenerate_AnEmptyReplyAddsNoPart(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)

	events := regenerateRun(t, h, genkitxtest.Turn{Text: "   "})

	require.Empty(t, eventsOf[model.CitationRegenerated](events))
	steps := modelSteps(h)
	require.Equal(t, convmodel.StepOutcomeSkipped, steps[len(steps)-1].Outcome)
	require.Equal(t, "completed", string(h.store.finished[0].Status))
}

func TestRegenerate_ARecheckThatCannotRunKeepsTheFlagCount(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.2)) // the re-check finds no scripted answer and fails
	h := newHarness(t, withCitationCheck(decisions), withRegenerate(true))

	events := regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	require.Equal(t, []model.CitationRegenerated{{Text: regeneratedAnswer, FlagsBefore: 1, FlagsAfter: 1}}, eventsOf[model.CitationRegenerated](events),
		"nothing is known to have improved")
}

func TestRegenerate_AReplyWithoutCitationsIsNotRechecked(t *testing.T) {
	h, decisions := regenerateHarness(t, 0.9)

	events := regenerateRun(t, h, genkitxtest.Turn{Text: "Hoàn tiền trong 7 ngày."})

	require.Len(t, decisions.Requests(), 1, "no pairs, no second decision call")
	require.Equal(t, 1, eventsOf[model.CitationRegenerated](events)[0].FlagsAfter)
}

func TestRegenerate_CallsAreLedgeredAndStepsAreMarked(t *testing.T) {
	h, decisions := regenerateHarness(t, 0.9, withFakeLedger(t, nil))
	decisions.ReportCost(0.001)

	regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	steps := modelSteps(h)
	require.Len(t, steps, 3, "search step, answer step, regeneration step")
	regeneration := steps[2]
	require.JSONEq(t, `{"promptRunes":`+string(promptRunesOf(t, regeneration))+`,"toolsOffered":[],"regenerate":true}`, string(regeneration.Detail))
	require.NotContains(t, string(steps[1].Detail), "regenerate", "an ordinary model step carries no marker")
	var rows []int
	for _, call := range h.ledger.callsOfRole(llmmodel.RoleChatDefault) {
		if call.Step == regeneration.Step {
			rows = append(rows, call.Step)
		}
	}
	require.Equal(t, []int{regeneration.Step}, rows, "one chat.default ledger row on the regeneration step")
	var after int
	for _, call := range h.ledger.callsOfRole(llmmodel.RoleDecision) {
		if call.Step > regeneration.Step {
			after++
		}
	}
	require.Equal(t, 1, after, "plus one decision call for the re-check")
}

func promptRunesOf(t *testing.T, step convmodel.RunStep) json.RawMessage {
	t.Helper()
	var detail struct {
		PromptRunes json.RawMessage `json:"promptRunes"`
	}
	require.NoError(t, json.Unmarshal(step.Detail, &detail))
	return detail.PromptRunes
}

func TestRegenerate_TheUsersTextIsNeverReplaced(t *testing.T) {
	h, _ := regenerateHarness(t, 0.9)

	regenerateRun(t, h, genkitxtest.Turn{Text: regeneratedAnswer})

	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, m := range h.store.messages {
		if m.Role == "user" {
			require.NotContains(t, string(m.Parts), regenerateLabel)
		}
	}
}
