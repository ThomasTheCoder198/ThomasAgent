package service_test

import (
	"encoding/json"
	"fmt"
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
	evidenceJoin   = "\n" // the separator the check puts between the cited blocks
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

// multiBlockSource answers kb_search with one result of source n holding one block per text, labelled [n.1], [n.2]...
func multiBlockSource(n int, texts ...string) json.RawMessage {
	blocks := make([]map[string]any, 0, len(texts))
	for k, text := range texts {
		blocks = append(blocks, map[string]any{
			"label": fmt.Sprintf("[%d.%d]", n, k+1), "blockId": fmt.Sprintf("b-%d-%d", n, k), "text": text,
			"locator": map[string]any{"kind": "pdf_bbox", "page": 3},
		})
	}
	raw, _ := json.Marshal(map[string]any{"insufficientEvidence": false, "results": []map[string]any{{
		"source": n, "chunkId": fmt.Sprintf("c-%d", n), "fileId": "2b1e7c3a-0000-4000-8000-000000000002", "fileName": "policy.pdf",
		"fileVersion": testFileVersion, "nodeId": "9b2f0c1e-0000-4000-8000-000000000001", "section": []string{"Chính sách"},
		"pageStart": 3, "pageEnd": 3, "score": 0.9, "blocks": blocks,
	}}})
	return raw
}

// stackedRun cites the stacked markers after a search that returns source 1 with two blocks.
func stackedRun(t *testing.T, h *harness, answer string) {
	t.Helper()
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}},
		genkitxtest.Turn{Text: answer},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return multiBlockSource(1, refundEvidence, feeEvidence), nil
	}
	h.runAll(t, "Chính sách hoàn tiền?")
}

// sentPairs is what the one decision request asked: its question count and the request as JSON, in which the claims and
// evidence appear as pairState fields.
func sentPairs(t *testing.T, decisions *genkitxtest.DecisionsServer) (count int, sent string) {
	t.Helper()
	require.Len(t, decisions.Requests(), 1)
	body := decisions.Requests()[0].Body
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	return len(body["questions"].(map[string]any)), string(raw)
}

// pairField is how a claim or evidence text appears in the request JSON.
func pairField(t *testing.T, field, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return `"` + field + `":` + string(raw)
}

// A claim written over several blocks of one source cites them stacked; each block alone does not carry it, so they are
// judged together as one pair.
func TestCitationCheck_StackedMarkersOfOneSourceAreOnePair(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))

	stackedRun(t, h, "Hoàn tiền trong 7 ngày và phí đổi trả là 50.000 đồng [1.1][1.2].")

	count, sent := sentPairs(t, decisions)
	require.Equal(t, 1, count, "one sentence is one pair however many markers it carries")
	require.Contains(t, sent, pairField(t, "evidence", refundEvidence+evidenceJoin+feeEvidence), "the cited blocks in citation order")
	require.JSONEq(t, `{"pairs":1,"flagged":0}`, string(stepDetails(h, "citation_check")[0]))
}

func TestCitationCheck_ABlockCitedTwiceIsSentOnce(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))

	stackedRun(t, h, "Hoàn tiền trong 7 ngày, phí 50.000 đồng [1][1.2][1.2].")

	count, sent := sentPairs(t, decisions)
	require.Equal(t, 1, count)
	require.Contains(t, sent, pairField(t, "evidence", refundEvidence+evidenceJoin+feeEvidence), "a bare [1] already holds block 1.2")
}

// [3.4][4.4]: the claim may combine facts of two sources, so both are evidence of one pair.
func TestCitationCheck_StackedMarkersOfTwoSourcesAreOnePair(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))

	events := citedRun(t, h, "Hoàn tiền trong 7 ngày và phí đổi trả là 50.000 đồng [1.1][2.1].")

	count, sent := sentPairs(t, decisions)
	require.Equal(t, 1, count)
	require.Contains(t, sent, pairField(t, "evidence", refundEvidence+evidenceJoin+feeEvidence))
	require.Empty(t, eventsOf[model.CitationFlags](events))
}

// Joining the evidence must not hide a claim that none of the cited blocks supports: the pair is flagged on every
// source it cites, which is what the pills of those sources show.
func TestCitationCheck_UnsupportedJointEvidenceFlagsEverySource(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.1))
	h := newHarness(t, withCitationCheck(decisions))

	events := citedRun(t, h, "Miễn phí vận chuyển toàn quốc [1.1][2.1].")

	flags := eventsOf[model.CitationFlags](events)
	require.Len(t, flags, 1)
	require.Equal(t, []model.CitationFlag{
		{SourceID: "S1", Claim: "Miễn phí vận chuyển toàn quốc.", Probability: 0.1},
		{SourceID: "S2", Claim: "Miễn phí vận chuyển toàn quốc.", Probability: 0.1},
	}, flags[0].Flags)
	require.JSONEq(t, `{"pairs":1,"flagged":1}`, string(stepDetails(h, "citation_check")[0]), "the step counts pairs, not sources")
}

func TestCitationCheck_AMarkerOfAnUnknownSourceDoesNotDiluteTheEvidence(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))

	events := citedRun(t, h, "Hoàn tiền trong 7 ngày [1.1][9.1].")

	_, sent := sentPairs(t, decisions)
	require.Contains(t, sent, pairField(t, "evidence", refundEvidence))
	require.Empty(t, eventsOf[model.CitationFlags](events))
}

// A claim cut at an ellipsis inside parentheses would be judged on a fragment.
func TestCitationCheck_AnEllipsisInParenthesesKeepsTheWholeClaim(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, noul(0.9))
	h := newHarness(t, withCitationCheck(decisions))

	citedRun(t, h, "Công cụ trả về đoạn trích (kèm …tên file…), agent dùng chúng để trả lời [1.1].")

	count, sent := sentPairs(t, decisions)
	require.Equal(t, 1, count)
	require.Contains(t, sent, pairField(t, "claim", "Công cụ trả về đoạn trích (kèm …tên file…), agent dùng chúng để trả lời."))
}
