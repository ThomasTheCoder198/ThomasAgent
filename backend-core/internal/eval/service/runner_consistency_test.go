package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

// 6.1-9 item 5: B2 reported faithfulness value 0.632 over 212 items next to runs averaging 0.716, because the runs only
// averaged the items that had judge repeats while the value also counted the zero-filled ones.
func TestReport_ValueIsTheMeanOfTheRunsEvenWhenAnItemIsZeroFilled(t *testing.T) {
	judged := a2Item("g-judged")
	noSource := a2Item("g-no-source")
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, turns: map[string]model.Turn{noSource.Question: {Answer: "không có nguồn"}}}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withMetrics(model.MetricFaithfulness))
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{judged, noSource}, Repeats: 3})
	require.NoError(t, err)
	metric := rep.Metrics[model.MetricFaithfulness]
	require.Len(t, metric.PerItem, 2)
	require.InDelta(t, 0.8, metric.PerItem[0].Score, 1e-9)
	require.Zero(t, metric.PerItem[1].Score)
	require.Len(t, metric.Runs, 3)
	for _, run := range metric.Runs {
		require.InDelta(t, 0.4, run, 1e-9, "a zero-filled item counts as 0 in every run")
	}
	require.InDelta(t, 0.4, *metric.Value, 1e-9)
}

func TestReport_ValueEqualsTheMeanOfRunsForEveryMetricOfOneRun(t *testing.T) {
	l := newFakeLedger()
	judge := newLedgeredJudge(l, 0)
	judge.score = func(_ string, repeat int) float64 { return float64(repeat) / 4 }
	noSource := a2Item("g-no-source")
	driver := &fakeDriver{ledger: l, turns: map[string]model.Turn{noSource.Question: {Answer: "không có nguồn"}}}
	r := newRunner(t, driver, judge, l)
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{a2Item("g-1"), noSource}, Repeats: 3})
	require.NoError(t, err)
	for _, name := range []string{model.MetricFaithfulness, model.MetricCitationPrec, model.MetricAnswerRelevance} {
		metric := rep.Metrics[name]
		var sum float64
		for _, run := range metric.Runs {
			sum += run
		}
		require.InDelta(t, sum/float64(len(metric.Runs)), *metric.Value, 1e-9, name)
	}
}

// 6.1-9 item 6: a smalltalk item has no evidence to be faithful to, so it keeps relevance only.
func TestReport_ASmalltalkItemIsNotScoredOnEvidenceMetrics(t *testing.T) {
	item := model.Item{ID: "g-a1", Category: model.CategoryNoRetrieval, Question: "chào bạn", ExpectedAnswer: "Chào bạn!"}
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, turns: map[string]model.Turn{item.Question: {Answer: "Chào bạn!", Route: config.RouteSmalltalk}}}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l)
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{item}, Repeats: 1})
	require.NoError(t, err)
	for _, name := range []string{model.MetricFaithfulness, model.MetricAnswerCorrect, model.MetricCitationPrec} {
		require.Zero(t, rep.Metrics[name].N, name)
		require.Nil(t, rep.Metrics[name].Value, name)
	}
	require.Equal(t, 1, rep.Metrics[model.MetricAnswerRelevance].N)
	require.Equal(t, 1, l.rows(roleEvalJudge), "only the relevance judge call is made")
	require.NotNil(t, rep.Metrics[model.MetricRouterFastPrec].Value)
}

func TestMetricApplicability_NamesWhatEachCategoryIsScoredOn(t *testing.T) {
	require.False(t, metricApplies(model.CategoryNoRetrieval, model.MetricFaithfulness))
	require.False(t, metricApplies(model.CategoryNoRetrieval, model.MetricAnswerCorrect))
	require.False(t, metricApplies(model.CategoryNoRetrieval, model.MetricCitationPrec))
	require.True(t, metricApplies(model.CategoryNoRetrieval, model.MetricAnswerRelevance))
	require.True(t, metricApplies(model.CategoryDocumentQA, model.MetricFaithfulness))
	require.True(t, metricApplies(model.CategoryOutOfScope, model.MetricFaithfulness))
}

// 6.1-9 item 5: real answers cite with [n] or [n.k] (prompt.go, ragx LABEL_FORMAT); the extractor read only [n].
func TestCitationPairs_ReadBlockLabelsAndSourceNumbers(t *testing.T) {
	turn := model.Turn{
		Answer: "Hoàn tiền trong 7 ngày [1.2]. Phí là 5% [2].\nKhông có nguồn [9].",
		Sources: []model.Source{
			{ID: "S1", BlockLabels: []string{"[1.1]", "[1.2]"}, BlockTexts: []string{"mở đầu", "hoàn tiền 7 ngày"}},
			{ID: "S2", BlockLabels: []string{"[2.1]"}, BlockTexts: []string{"phí 5%"}},
		},
	}
	require.Equal(t, []model.Pair{
		{Claim: "Hoàn tiền trong 7 ngày. Phí là 5%.", Evidence: "hoàn tiền 7 ngày\nphí 5%"},
	}, citationPairs(turn))
}
