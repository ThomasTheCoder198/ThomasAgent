package service_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

const (
	refundEvidence = "Hoàn tiền trong 7 ngày."
	feeEvidence    = "Phí đổi trả là 50.000 đồng."
)

// withCitationCheck turns O4 on with a System One decision model and no router.
func withCitationCheck(decisions *genkitxtest.DecisionsServer) func(*harness) {
	return func(h *harness) {
		h.deps.Config.CitationCheckEnabled = true
		h.deps.DecisionTimeout = 5 * time.Second
		models := h.deps.Models.(fakeModels)
		models.decision = decisionModel(decisions)
		h.deps.Models = models
	}
}

// noul answers one citation question per probability, keyed as systemoneDecider asks them.
func noul(probabilities ...float64) map[string]any {
	answers := map[string]any{}
	for i, p := range probabilities {
		answers["pair_"+strconv.Itoa(i)] = map[string]any{"type": "noul", "noul": p}
	}
	return answers
}

// citedRun searches once (two sources), then answers with the given text.
func citedRun(t *testing.T, h *harness, answer string) []model.Event {
	t.Helper()
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}},
		genkitxtest.Turn{Text: answer},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, refundEvidence}, chunkSpec{"c-2", 2, feeEvidence}), nil
	}
	return h.runAll(t, "Chính sách hoàn tiền?")
}

func TestCitationCheck_FlagsUnsupportedClaims(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9, 0.2))
	h := newHarness(t, withCitationCheck(decisions))

	events := citedRun(t, h, "Được hoàn tiền trong 7 ngày [1]. Miễn phí đổi trả [2.1].")

	flags := eventsOf[model.CitationFlags](events)
	require.Len(t, flags, 1)
	require.Equal(t, []model.CitationFlag{{SourceID: "S2", Claim: "Miễn phí đổi trả.", Probability: 0.2}}, flags[0].Flags)
	require.IsType(t, model.Finish{}, events[len(events)-1])
	require.Equal(t, "success", stepOutcome(h, "citation_check"))
	details := stepDetails(h, "citation_check")
	require.Len(t, details, 1)
	require.JSONEq(t, `{"pairs":2,"flagged":1}`, string(details[0]), "two checked pairs, one below the flag threshold")
	require.Contains(t, string(h.store.assistant[0].Parts), `"data-citations"`)
	sent, err := json.Marshal(decisions.Requests()[0].Body)
	require.NoError(t, err)
	require.Contains(t, string(sent), feeEvidence, "a [n.k] marker sends that block as evidence")
	require.Equal(t, "Được hoàn tiền trong 7 ngày [1]. Miễn phí đổi trả [2.1].", answerText(events), "O4 never edits the answer")
}

// Index Review Focus #5.
func TestCitationCheck_FailureOmitsFlags(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t)
	decisions.Fail(503)
	h := newHarness(t, withCitationCheck(decisions))

	events := citedRun(t, h, "Được hoàn tiền trong 7 ngày [1].")

	require.Empty(t, eventsOf[model.CitationFlags](events))
	require.IsType(t, model.Finish{}, events[len(events)-1])
	require.Equal(t, "completed", string(h.store.finished[0].Status))
	require.Equal(t, "error", stepOutcome(h, "citation_check"))
	require.NotContains(t, string(h.store.assistant[0].Parts), `"data-citations"`)
}

func TestCitationCheck_AllSupportedAddsNoPart(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))

	events := citedRun(t, h, "Được hoàn tiền trong 7 ngày [1].")

	require.Empty(t, eventsOf[model.CitationFlags](events))
	require.Equal(t, "success", stepOutcome(h, "citation_check"))
}

// B2-11 as this task makes it precise: a marker after the full stop belongs to the sentence before, decimals and
// [n.k] never split a sentence, and a marker to a source the run never returned is skipped.
func TestCitationCheck_PairsFollowTheMarkers(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9, 0.9))
	h := newHarness(t, withCitationCheck(decisions))

	citedRun(t, h, "Được hoàn tiền trong 7 ngày. [1] Phí là 7.5% [2.1]! Không rõ [9].")

	body := decisions.Requests()[0].Body
	require.Len(t, body["questions"], 2)
	sent, err := json.Marshal(body)
	require.NoError(t, err)
	require.Contains(t, string(sent), `"claim":"Được hoàn tiền trong 7 ngày."`)
	require.Contains(t, string(sent), `"claim":"Phí là 7.5%!"`)
	require.NotContains(t, string(sent), "Không rõ")
}

func TestCitationCheck_NoMarkersMakesNoCall(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t)
	h := newHarness(t, withCitationCheck(decisions))

	citedRun(t, h, "Không tìm thấy thông tin phù hợp.")

	require.Empty(t, decisions.Requests())
	require.NotContains(t, h.store.stepKinds(), "citation_check")
}
