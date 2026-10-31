package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
)

const roleEvalJudge = "eval_judge"

func TestRun_ExportsCitedPairsFromScoredA2A6Only(t *testing.T) {
	ledger := newFakeLedger()
	driver := &fakeDriver{ledger: ledger}
	runner := newRunner(t, driver, newLedgeredJudge(ledger, 0), ledger)
	var pairs []model.Pair
	items := []model.Item{a2Item("g-a2"), {ID: "g-a1", Category: model.CategoryNoRetrieval, Question: "g-a1"},
		{ID: "g-a6", Category: model.CategoryAggregation, Question: "g-a6"}}
	_, err := runner.Run(ctx, model.RunInput{Items: items, Repeats: 1, CitationPairsOut: &pairs})
	require.NoError(t, err)
	require.Len(t, pairs, 2)
	require.Equal(t, policyBlock, pairs[0].Evidence)
}

func TestRun_CostPerRunIsTheScoredRunsLedgerSumAndExcludesWarmupAndJudge(t *testing.T) {
	l := newFakeLedger()
	r := newRunner(t, &fakeDriver{ledger: l, costByRun: map[string]float64{"main": 0.02, "warm": 0.5}}, newLedgeredJudge(l, 0.3), l)
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{followUpItemWithOneWarmupTurn()}, Repeats: 3})
	require.NoError(t, err)
	require.InDelta(t, 0.02, rep.Cost.PerRunUSD, 1e-9) // the scored run_id only
	require.InDelta(t, 0.5, rep.Cost.WarmupCostUSD, 1e-9)
	require.InDelta(t, 3.6, rep.Cost.JudgeCostUSD, 1e-9) // 4 judged metrics x 3 repeats x 0.3, read back from the eval_judge ledger rows
	require.Equal(t, 12, l.rows(roleEvalJudge))
	for _, row := range l.entries(roleEvalJudge) {
		require.Nil(t, row.RunID)                // judge rows carry no run, so no run's cost/run can include them
		require.Equal(t, evalOrg, row.Tenant)    // filterable on the Usage page and counted for the org cap
		require.Contains(t, row.CallKey, "g-f:") // eval-judge:<run>:<item>:<metric>:<repeat>
		require.Contains(t, row.CallKey, "eval-judge:")
	}
	require.Equal(t, []string{warmupText, mainQuestion}, runnerAsked(r), "the A3 history is replayed live, user turns only, then the scored question")
	require.Equal(t, 1, rep.Counts.Scored)
}

func runnerAsked(r RunnerService) []string {
	return r.(*RunnerServiceImpl).deps.Driver.(*fakeDriver).asked
}

func TestRun_TheDailyCapCountsJudgeAndChatCallsAndStopsTheRunCleanly(t *testing.T) {
	// Cap 0.10 USD. The gate is checked BEFORE each call (never after), so a call that starts under the cap is allowed to
	// finish even when it crosses it. Costs: judge 0.03, chat 0.04, one judge call per item.
	l := newFakeLedger()
	gate := newFakeGate(l, 0.10)
	driver := &fakeDriver{ledger: l, chatCost: 0.04} // a pointer, so the test can read driver.calls
	judge := newLedgeredJudge(l, 0.03)
	r := newRunner(t, driver, judge, l, withGate(gate), withMetrics("faithfulness")) // one judge call per item
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1})
	require.NoError(t, err) // a cap stop is a clean, Incomplete report, not an error
	require.True(t, rep.Incomplete)
	require.Equal(t, 2, driver.calls) // the second chat call finished: the check ran at 0.07, under the cap
	require.Equal(t, 1, judge.calls)  // the judge call after it was refused before it was made
	require.InDelta(t, 0.11, l.total(), 1e-9)
	require.Equal(t, 1, rep.Counts.Scored)
	require.Equal(t, []string{"g-2", "g-3"}, rep.SkippedIDs)
	require.InDelta(t, 0.03, rep.Cost.JudgeCostUSD, 1e-9)
	require.Zero(t, gate.limitWrites) // the runner never changes a limit
}

func TestRun_AChatCallThatStartsAtOrOverTheCapIsRefusedBeforeItIsMade(t *testing.T) {
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, chatCost: 0.04}
	r := newRunner(t, driver, newLedgeredJudge(l, 0.03), l, withGate(newFakeGate(l, 0.07)), withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1})
	require.NoError(t, err)
	require.True(t, rep.Incomplete)
	require.Equal(t, 1, driver.calls) // no second chat call at all
	require.InDelta(t, 0.07, l.total(), 1e-9)
	require.Equal(t, []string{"g-2", "g-3"}, rep.SkippedIDs)
}

func TestRun_AServerSideCapRefusalEndsTheLoopLikeTheClientSideGate(t *testing.T) {
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, chatCost: 0.01, fail: map[string]error{a2Item("g-2").Question: errors.ErrBudgetDailyExceeded}}
	r := newRunner(t, driver, newLedgeredJudge(l, 0.01), l, withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1})
	require.NoError(t, err)
	require.True(t, rep.Incomplete)
	require.Equal(t, 2, driver.calls)
	require.Equal(t, []string{"g-2", "g-3"}, rep.SkippedIDs)
}

func TestRun_AnIncompleteReportSaysSoInItsJSON(t *testing.T) {
	l := newFakeLedger()
	r := newRunner(t, &fakeDriver{ledger: l, chatCost: 0.04}, newLedgeredJudge(l, 0.03), l, withGate(newFakeGate(l, 0.07)), withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1, Label: "m6-test", SetSha256: "abc"})
	require.NoError(t, err)
	raw, err := json.Marshal(rep)
	require.NoError(t, err)
	var envelope map[string]any
	require.NoError(t, json.Unmarshal(raw, &envelope))
	require.Equal(t, true, envelope["incomplete"])
	require.Equal(t, []any{"g-2", "g-3"}, envelope["skipped"])
	require.Equal(t, "m6-report/1", envelope["schema"])
	require.Equal(t, "e2e-incomplete", envelope["kind"], "ragx eval compare must reject a budget-stopped report as an unknown kind")
	require.Equal(t, "ledger", envelope["costSource"])
	require.Equal(t, "abc", envelope["setSha256"])
}

func TestRun_AJudgeCallThatWouldCrossTheCapIsRefusedBeforeItIsMade(t *testing.T) {
	l := newFakeLedger()
	gate := newFakeGate(l, 0.01)
	l.add("chat", nil, 0.02) // already over
	j := newLedgeredJudge(l, 0.03)
	_, _, err := newGuardedJudge(j, gate).Faithfulness(ctx, "a", []string{"e"})
	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	require.Equal(t, 0, j.calls) // no provider call, no ledger row
	require.Equal(t, 0, l.rows(roleEvalJudge))
}

func TestRun_RefusesWithoutAnIndependentJudgeModel(t *testing.T) {
	env := newJudgeEnv()
	jevID, chatID := uuid.New(), uuid.New()
	env.resolver.byID[jevID] = resolvedModel("judge/jev", llmmodel.CapabilityChat, llmmodel.CapabilityDecision)
	env.resolver.byID[chatID] = env.chat // equals the model resolved for chat.default
	for name, id := range map[string]string{
		"empty": "", "unknown model": uuid.NewString(), "jev (decision)": jevID.String(), "role under test": chatID.String(),
	} {
		t.Run(name, func(t *testing.T) {
			cfg := env.config()
			cfg.JudgeModelID = id
			r := newRunnerWith(t, cfg, env)
			_, err := r.Run(ctx, model.RunInput{Items: threeItems()})
			require.Error(t, err)
			require.True(t, stderrors.Is(err, errors.ErrEvalJudgeNotConfigured) || stderrors.Is(err, errors.ErrEvalJudgeNotIndependent))
			require.Zero(t, r.(*RunnerServiceImpl).deps.Driver.(*fakeDriver).calls, "refused before any chat call")
		})
	}
}

func TestEstimate_JudgeIsTokensTimesPriceAndRefusesAboveMaxRunUSD(t *testing.T) {
	price := Price{InputUSDPerToken: 1e-6, OutputUSDPerToken: 4e-6}
	r := newRunner(t, &fakeDriver{}, fakeJudge{}, newFakeLedger(), withPrice(price), withHeadroom(100), withMaxRun(2.00),
		withEvalConfig(func(c *config.EvalConfig) { c.JudgeInputTokens, c.JudgeOutputTokens = 1500, 60 }))
	est, err := r.Estimate(ctx, model.EstimateInput{Items: 200, Repeats: 3, BaselineRunUSD: 0.03})
	require.NoError(t, err)
	require.False(t, est.Fits)
	require.InDelta(t, 200*0.03, est.ChatUSD, 1e-9)
	require.InDelta(t, 200*3*4*(1500*1e-6+60*4e-6), est.JudgeUSD, 1e-9)
	require.InDelta(t, est.ChatUSD+est.JudgeUSD, est.TotalUSD, 1e-9)
	require.Contains(t, est.Reason, "eval.max_run_usd") // 200*0.03 + judge > 2.00
}

func TestEstimate_RefusesUnderTheDailyHeadroomAndPointsAtTheCoordinatorOverride(t *testing.T) {
	r := newRunner(t, &fakeDriver{}, fakeJudge{}, newFakeLedger(), withHeadroom(0.5), withMaxRun(10))
	est, err := r.Estimate(ctx, model.EstimateInput{Items: 50, Repeats: 1, BaselineRunUSD: 0.03})
	require.NoError(t, err)
	require.False(t, est.Fits)
	require.InDelta(t, 0.5, est.HeadroomUSD, 1e-9)
	require.Contains(t, est.Reason, "raise-today") // the coordinator uses the existing override; the runner has no such flag
}

func TestEstimate_AnEstimateThatFitsSaysSo(t *testing.T) {
	r := newRunner(t, &fakeDriver{}, fakeJudge{}, newFakeLedger(), withHeadroom(5), withMaxRun(2))
	est, err := r.Estimate(ctx, model.EstimateInput{Items: 10, Repeats: 1, BaselineRunUSD: 0.03})
	require.NoError(t, err)
	require.True(t, est.Fits)
	require.Empty(t, est.Reason)
}

func TestEstimate_AnUnpricedJudgeModelIsARefusalNotAGuess(t *testing.T) {
	driver := &fakeDriver{}
	r := newRunner(t, driver, fakeJudge{}, newFakeLedger(), withUnpricedJudgeModel(), withHeadroom(100), withMaxRun(10)) // PriceLookup: ok=false
	_, err := r.Estimate(ctx, model.EstimateInput{Items: 10, Repeats: 3, BaselineRunUSD: 0.03})
	require.ErrorIs(t, err, errors.ErrEvalBudgetRefused) // never a zero or averaged price
	require.ErrorContains(t, err, "judge model has no price")
	_, err = r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1})
	require.ErrorIs(t, err, errors.ErrEvalBudgetRefused) // Run estimates first, so the same refusal ...
	require.Zero(t, driver.calls)                        // ... and no chat call, no ledger row, no spend
}

func TestRun_AnEstimateThatDoesNotFitRefusesBeforeAnyCall(t *testing.T) {
	driver := &fakeDriver{}
	l := newFakeLedger()
	r := newRunner(t, driver, newLedgeredJudge(l, 0.1), l, withHeadroom(0.01), withMaxRun(10))
	_, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1, BaselineRunUSD: 0.5})
	require.ErrorIs(t, err, errors.ErrEvalBudgetRefused)
	require.ErrorContains(t, err, "raise-today")
	require.Zero(t, driver.calls)
}

func TestRun_AnItemWhoseStreamFailedIsNotScoredAndTheLoopContinues(t *testing.T) {
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, chatCost: 0.01, fail: map[string]error{a2Item("g-1").Question: errors.ErrEvalStreamTruncated}}
	r := newRunner(t, driver, newLedgeredJudge(l, 0.01), l, withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 1})
	require.NoError(t, err)
	require.False(t, rep.Incomplete, "an item failure is not a budget stop")
	require.Equal(t, 2, rep.Counts.Scored)
	require.Equal(t, []string{"g-1"}, rep.SkippedIDs)
	require.Equal(t, model.OutcomeError, rep.Items[0].Outcome["status"])
	require.Equal(t, 3, driver.calls)
}

func TestRun_UnpricedChatRowsAreCountedSoTheGateCanRejectTheReport(t *testing.T) {
	l := newFakeLedger()
	unpriced := genkitx.Usage{InputTokens: 100, OutputTokens: 10, CachedTokens: 40}
	r := newRunner(t, &fakeDriver{ledger: l, usage: &unpriced}, newLedgeredJudge(l, 0.01), l, withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems()[:1], Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, 1, rep.Cost.UnpricedCalls)
	require.InDelta(t, 0.4, rep.Cost.CachedShare, 1e-9, "cached input tokens over input tokens of the scored run")
}

func TestRun_PricedCallsAreCountedBySource(t *testing.T) {
	l := newFakeLedger()
	r := newRunner(t, &fakeDriver{ledger: l, chatCost: 0.01}, newLedgeredJudge(l, 0.01), l, withMetrics("faithfulness"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems()[:2], Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, 2, rep.Cost.Priced.Provider)
	require.Zero(t, rep.Cost.UnpricedCalls)
	require.InDelta(t, 0.01, rep.Cost.PerRunUSD, 1e-9, "sum of the scored runs divided by the scored count")
}

func TestRun_JudgeMetricsAreTheMeanOfTheRepeatsAndKeepTheRuns(t *testing.T) {
	l := newFakeLedger()
	judge := newLedgeredJudge(l, 0)
	judge.score = func(_ string, repeat int) float64 { return float64(repeat) / 4 } // 0.25, 0.5, 0.75
	r := newRunner(t, &fakeDriver{ledger: l}, judge, l, withMetrics("answerRelevance"))
	rep, err := r.Run(ctx, model.RunInput{Items: threeItems()[:2], Repeats: 3})
	require.NoError(t, err)
	metric := rep.Metrics[model.MetricAnswerRelevance]
	require.Equal(t, []float64{0.25, 0.5, 0.75}, metric.Runs)
	require.InDelta(t, 0.5, *metric.Value, 1e-9)
	require.Equal(t, 2, metric.N)
	require.Equal(t, []model.ItemScore{{ID: "g-1", Score: 0.5}, {ID: "g-2", Score: 0.5}}, metric.PerItem)
	require.Equal(t, 6, l.rows(roleEvalJudge), "2 items x 3 repeats x 1 metric")
}

func TestRun_RepeatsMultiplyJudgeCallsOnlyNotChatCalls(t *testing.T) {
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withMetrics("answerRelevance"))
	_, err := r.Run(ctx, model.RunInput{Items: threeItems(), Repeats: 3})
	require.NoError(t, err)
	require.Equal(t, 3, driver.calls)
}

// answerSpy records the answers the judge is asked about.
type answerSpy struct {
	fakeJudge
	mu      sync.Mutex
	answers []string
}

func (s *answerSpy) AnswerRelevance(_ context.Context, _, answer string) (float64, genkitx.Usage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, answer)
	return 1, genkitx.Usage{}, nil
}

func regeneratedTurn() model.Turn {
	turn := policyTurn()
	turn.Answer, turn.Regenerated = "câu trả lời bị gắn cờ [1].", "câu trả lời viết lại [1]."
	return turn
}

// M6 6.2-3: --score-regenerated judges the regenerated text of an item that has one; nothing else changes.
func TestRun_ScoreRegeneratedJudgesTheRegeneratedAnswerWhereThereIsOne(t *testing.T) {
	for name, tc := range map[string]struct {
		score bool
		want  string
	}{"on": {true, "câu trả lời viết lại [1]."}, "off": {false, "câu trả lời bị gắn cờ [1]."}} {
		t.Run(name, func(t *testing.T) {
			l := newFakeLedger()
			spy := &answerSpy{}
			driver := &fakeDriver{ledger: l, turns: map[string]model.Turn{"g-1 " + mainQuestion: regeneratedTurn()}}
			r := newRunner(t, driver, spy, l, withMetrics("answerRelevance"))

			rep, err := r.Run(ctx, model.RunInput{Items: threeItems()[:2], Repeats: 1, ScoreRegenerated: tc.score})

			require.NoError(t, err)
			require.ElementsMatch(t, []string{tc.want, policyAnswer}, spy.answers, "g-2 has no regeneration and is judged as it answered")
			require.Equal(t, 2, rep.Counts.Scored)
		})
	}
}
