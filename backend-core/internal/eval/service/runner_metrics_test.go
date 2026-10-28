package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

func runMetrics(t *testing.T, items []model.Item, turns map[string]model.Turn) model.Report {
	t.Helper()
	l := newFakeLedger()
	r := newRunner(t, &fakeDriver{ledger: l, chatCost: 0.01, turns: turns}, newLedgeredJudge(l, 0.01), l, withMetrics("answerRelevance"))
	rep, err := r.Run(ctx, model.RunInput{Items: items, Repeats: 1})
	require.NoError(t, err)
	return rep
}

func metricValue(t *testing.T, rep model.Report, name string) float64 {
	t.Helper()
	m, ok := rep.Metrics[name]
	require.True(t, ok, name)
	require.NotNil(t, m.Value, name)
	return *m.Value
}

func TestMetrics_RecallMrrAndLocatorUseTheNormalisedQuoteAgainstTheReturnedSources(t *testing.T) {
	hit := a2Item("g-hit")
	miss := a2Item("g-miss")
	late := a2Item("g-late")
	turns := map[string]model.Turn{
		hit.Question: {Answer: "ok", Sources: []model.Source{{ID: "S1", FileName: "policy.pdf", BlockTexts: []string{"HOÀN  tiền trong 7\nNGÀY làm việc"}}}},
		miss.Question: {Answer: "ok", Sources: []model.Source{{ID: "S1", FileName: "other.pdf", BlockTexts: []string{"hoàn tiền trong 7 ngày"}}, // right text, wrong file
			{ID: "S2", FileName: "policy.pdf", BlockTexts: []string{"không liên quan"}}}},
		late.Question: {Answer: "ok", Sources: []model.Source{{ID: "S1", FileName: "policy.pdf", BlockTexts: []string{"a"}}, {ID: "S2", FileName: "policy.pdf", BlockTexts: []string{"b"}},
			{ID: "S3", FileName: "policy.pdf", BlockTexts: []string{"c"}}, {ID: "S4", FileName: "policy.pdf", BlockTexts: []string{"d"}}, {ID: "S5", FileName: "policy.pdf", BlockTexts: []string{"e"}},
			{ID: "S6", FileName: "policy.pdf", BlockTexts: []string{"hoàn tiền trong 7 ngày"}}}},
	}
	rep := runMetrics(t, []model.Item{hit, miss, late}, turns)

	recall5 := rep.Metrics[model.MetricRecall5]
	require.Equal(t, []model.ItemScore{{ID: "g-hit", Score: 1}, {ID: "g-miss", Score: 0}, {ID: "g-late", Score: 0}}, recall5.PerItem)
	require.Equal(t, []model.ItemScore{{ID: "g-hit", Score: 1}, {ID: "g-miss", Score: 0}, {ID: "g-late", Score: 1}}, rep.Metrics[model.MetricRecall8].PerItem)
	require.InDelta(t, (1+0+1.0/6)/3, metricValue(t, rep, model.MetricMRR), 1e-9)
	require.Equal(t, []model.ItemScore{{ID: "g-hit", Score: 1}, {ID: "g-miss", Score: 0}, {ID: "g-late", Score: 1}}, rep.Metrics[model.MetricLocatorAccuracy].PerItem)
	require.Equal(t, 3, recall5.N)
}

func TestMetrics_AQuoteLessFigureEntryMatchesTheFileAndPage(t *testing.T) {
	page := 4
	figure := model.Item{ID: "g-fig", Lang: "vi", Category: model.CategoryDocumentQA, Subtype: model.SubtypeFigure, Question: "biểu đồ?",
		Expected: []model.Expected{{File: "report.pdf", Page: &page}}}
	rep := runMetrics(t, []model.Item{figure}, map[string]model.Turn{"biểu đồ?": {Answer: "ok",
		Sources: []model.Source{{ID: "S1", FileName: "report.pdf", PageStart: 3, PageEnd: 3}, {ID: "S2", FileName: "report.pdf", PageStart: 4, PageEnd: 5}}}})
	require.Equal(t, []model.ItemScore{{ID: "g-fig", Score: 1}}, rep.Metrics[model.MetricRecall5].PerItem)
	require.InDelta(t, 0.5, metricValue(t, rep, model.MetricMRR), 1e-9)
}

func TestMetrics_LocatorAccuracyIsTheShareOfExpectedEntriesFound(t *testing.T) {
	item := a2Item("g-two")
	item.Expected = append(item.Expected, model.Expected{File: "policy.pdf", Quote: "không có trong nguồn"})
	rep := runMetrics(t, []model.Item{item}, nil)
	require.Equal(t, []model.ItemScore{{ID: "g-two", Score: 0.5}}, rep.Metrics[model.MetricLocatorAccuracy].PerItem)
}

func TestMetrics_NoEvidenceRateIsARefusalOrNoSourcesOnA1A4A5Only(t *testing.T) {
	a1 := model.Item{ID: "g-a1", Lang: "vi", Category: model.CategoryNoRetrieval, Question: "xin chào"}
	a4 := model.Item{ID: "g-a4", Lang: "vi", Category: model.CategoryOutOfScope, Question: "thời tiết?"}
	a5 := model.Item{ID: "g-a5", Lang: "vi", Category: model.CategoryNoEvidence, Question: "không có?"}
	turns := map[string]model.Turn{
		"xin chào":   {Answer: "Chào bạn!"},                                                                         // no sources
		"thời tiết?": {Answer: "Tôi không tìm thấy thông tin.", Sources: []model.Source{{ID: "S1", FileName: "x"}}}, // refusal text
		"không có?":  {Answer: "Là 5 ngày.", Sources: []model.Source{{ID: "S1", FileName: "x"}}},                    // confident answer: not a refusal
	}
	rep := runMetrics(t, []model.Item{a1, a4, a5, a2Item("g-a2")}, turns)
	m := rep.Metrics[model.MetricNoEvidenceRate]
	require.Equal(t, []model.ItemScore{{ID: "g-a1", Score: 1}, {ID: "g-a4", Score: 1}, {ID: "g-a5", Score: 0}}, m.PerItem)
	require.Equal(t, 3, m.N)
}

func TestMetrics_RouterFastPrecisionIsSetLevelOverTheFastPathItems(t *testing.T) {
	a1 := model.Item{ID: "g-a1", Lang: "vi", Category: model.CategoryNoRetrieval, Question: "xin chào"}
	a4 := model.Item{ID: "g-a4", Lang: "vi", Category: model.CategoryOutOfScope, Question: "thời tiết?"}
	wrong := a2Item("g-wrong") // an A2 question the router sent down the fast path: a false fast
	turns := map[string]model.Turn{
		"xin chào": {Answer: "chào", Route: "smalltalk"}, "thời tiết?": {Answer: "ngoài phạm vi", Route: "out_of_scope"},
		wrong.Question: {Answer: "chào", Route: "smalltalk"},
	}
	rep := runMetrics(t, []model.Item{a1, a4, wrong, a2Item("g-kb")}, turns)
	m := rep.Metrics[model.MetricRouterFastPrec]
	require.True(t, m.SetLevel)
	require.Nil(t, m.PerItem)
	require.Equal(t, 3, m.N)
	require.InDelta(t, 2.0/3, *m.Value, 1e-9)
}

func TestMetrics_NoFastRouteHasComparableZeroPrecision(t *testing.T) {
	item := a2Item("g-kb-only")
	rep := runMetrics(t, []model.Item{item}, nil)
	metric := rep.Metrics[model.MetricRouterFastPrec]
	require.Zero(t, metric.N)
	require.NotNil(t, metric.Value)
	require.Zero(t, *metric.Value)
}

func TestMetrics_AnswerCorrectnessIsJudgedOnlyForItemsWithAnExpectedAnswer(t *testing.T) {
	l := newFakeLedger()
	withAnswer := a2Item("g-answer")
	withAnswer.ExpectedAnswer = "7 ngày"
	r := newRunner(t, &fakeDriver{ledger: l}, newLedgeredJudge(l, 0), l, withMetrics("answerCorrectness"))
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{withAnswer, a2Item("g-plain")}, Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, []model.ItemScore{{ID: "g-answer", Score: 0.8}}, rep.Metrics[model.MetricAnswerCorrect].PerItem)
	require.Equal(t, 1, l.rows(roleEvalJudge))
}

func TestMetrics_MissingEvidenceAndCitationsStillHavePairedZeroScores(t *testing.T) {
	item := a2Item("g-no-evidence")
	l := newFakeLedger()
	r := newRunner(t, &fakeDriver{ledger: l, turns: map[string]model.Turn{item.Question: {Answer: "answer without citations"}}}, newLedgeredJudge(l, 0), l)
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{item}, Repeats: 1})
	require.NoError(t, err)
	for _, name := range []string{model.MetricFaithfulness, model.MetricCitationPrec} {
		require.Equal(t, []model.ItemScore{{ID: item.ID, Score: 0}}, rep.Metrics[name].PerItem)
	}
}

func TestMetrics_SlicesCarryDisplayValuesAndSetDerivedIDs(t *testing.T) {
	a := a2Item("g-1")
	b := a2Item("g-2")
	b.Lang, b.Format, b.Subtype = "en", "docx", "table"
	skipped := a2Item("g-3") // never runs: the cap stops the loop, but the slice id list is set-derived
	l := newFakeLedger()
	r := newRunner(t, &fakeDriver{ledger: l, chatCost: 0.04}, newLedgeredJudge(l, 0.03), l, withGate(newFakeGate(l, 0.07)), withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{a, b, skipped}, Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, []string{"g-1", "g-2", "g-3"}, rep.SliceIDs["category:A2"])
	require.Equal(t, []string{"g-1", "g-3"}, rep.SliceIDs["lang:vi"])
	require.Equal(t, []string{"g-2"}, rep.SliceIDs["format:docx"])
	require.Equal(t, []string{"g-2"}, rep.SliceIDs["subtype:table"])
	require.NotContains(t, rep.SliceIDs, "style:clean", "style slices are reported, not gated, so they carry no id list")
	require.InDelta(t, 1.0, *rep.Slices["lang:vi"][model.MetricRecall5].Value, 1e-9)
	require.Equal(t, 1, rep.Slices["lang:vi"][model.MetricRecall5].N, "only the scored item of the slice")
}

func TestReport_LatencyPercentilesFollowTheRagxFormula(t *testing.T) {
	require.InDelta(t, 2, percentile([]float64{4, 1, 3, 2}, 0.5), 1e-9)
	require.InDelta(t, 4, percentile([]float64{4, 1, 3, 2}, 0.95), 1e-9)
	require.InDelta(t, 7, percentile([]float64{7}, 0.5), 1e-9)
}
