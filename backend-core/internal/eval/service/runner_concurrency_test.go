package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const concurrencyTestWorkers = 4

func withConcurrency(n int) runnerOption {
	return withEvalConfig(func(c *config.EvalConfig) { c.Concurrency = n })
}

func manyItems(n int) []model.Item {
	items := make([]model.Item, n)
	for i := range items {
		items[i] = a2Item(fmt.Sprintf("g-%d", i+1))
	}
	return items
}

// 6.1-9 item 1: items run concurrently, but the report lists them in input order whatever order they finish in.
func TestRun_ConcurrentItemsKeepTheReportInInputOrder(t *testing.T) {
	items := manyItems(12)
	l := newFakeLedger()
	slowFirst := func(text string) time.Duration {
		for i, item := range items {
			if item.Question == text {
				return time.Duration(len(items)-i) * time.Millisecond
			}
		}
		return 0
	}
	driver := &fakeDriver{ledger: l, chatCost: 0.01, delay: slowFirst}
	r := newRunner(t, driver, newLedgeredJudge(l, 0.01), l, withMetrics("answerRelevance"), withConcurrency(concurrencyTestWorkers))
	rep, err := r.Run(ctx, model.RunInput{Items: items, Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, 12, rep.Counts.Scored)
	var outcomeIDs, perItemIDs []string
	for _, outcome := range rep.Items {
		outcomeIDs = append(outcomeIDs, outcome.ID)
	}
	for _, score := range rep.Metrics[model.MetricAnswerRelevance].PerItem {
		perItemIDs = append(perItemIDs, score.ID)
	}
	var want []string
	for _, item := range items {
		want = append(want, item.ID)
	}
	require.Equal(t, want, outcomeIDs)
	require.Equal(t, want, perItemIDs)
	require.InDelta(t, 0.01, rep.Cost.PerRunUSD, 1e-9)
	require.InDelta(t, 12*0.01, rep.Cost.JudgeCostUSD, 1e-9)
}

func TestRun_AtMostConcurrencyItemsAreInFlight(t *testing.T) {
	l := newFakeLedger()
	gauge := &inFlightDriver{fakeDriver: &fakeDriver{ledger: l}}
	r := newRunner(t, gauge, newLedgeredJudge(l, 0), l, withMetrics("answerRelevance"), withConcurrency(concurrencyTestWorkers))
	_, err := r.Run(ctx, model.RunInput{Items: manyItems(16), Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, concurrencyTestWorkers, gauge.peak(), "all workers busy at once, never more")
}

// The gate is read before every call, so under concurrency a stop can overshoot by the calls already in flight, never
// by a call that starts after the refusal; items never started are reported not run and the report is incomplete.
func TestRun_ADailyCapUnderConcurrencyStopsNewCallsAndKeepsOrder(t *testing.T) {
	const items, cost, capUSD = 20, 0.04, 0.10
	l := newFakeLedger()
	gate := newFakeGate(l, capUSD)
	driver := &fakeDriver{ledger: l, chatCost: cost, delay: func(string) time.Duration { return time.Millisecond }}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withGate(gate), withMetrics("answerRelevance"), withConcurrency(concurrencyTestWorkers))
	rep, err := r.Run(ctx, model.RunInput{Items: manyItems(items), Repeats: 1})
	require.NoError(t, err)
	require.True(t, rep.Incomplete)
	require.Zero(t, gate.limitWrites)
	require.LessOrEqual(t, driver.calls, 3+concurrencyTestWorkers-1, "calls that start under the cap, plus the ones already in flight")
	require.Len(t, rep.Items, items)
	ran := 0
	for i, outcome := range rep.Items {
		require.Equal(t, fmt.Sprintf("g-%d", i+1), outcome.ID)
		if outcome.Outcome["status"] == model.OutcomeScored || outcome.Outcome["status"] == model.OutcomeSkippedBudget {
			ran++
		}
	}
	require.Equal(t, rep.Counts.Scored+len(rep.SkippedIDs), items)
	require.Equal(t, driver.calls, countRunIDs(rep), "every chat call that was made is accounted for, none lost")
	require.Less(t, ran, items, "the run stopped before the end")
}

func TestRun_AServerSideRunCapRefusalEndsDispatchUnderConcurrency(t *testing.T) {
	items := manyItems(30)
	l := newFakeLedger()
	fail := map[string]error{}
	for _, item := range items[2:] {
		fail[item.Question] = errors.ErrRunBudgetExceeded
	}
	driver := &fakeDriver{ledger: l, chatCost: 0.01, fail: fail, delay: func(string) time.Duration { return time.Millisecond }}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withMetrics("answerRelevance"), withConcurrency(concurrencyTestWorkers))
	rep, err := r.Run(ctx, model.RunInput{Items: items, Repeats: 1})
	require.NoError(t, err)
	require.True(t, rep.Incomplete)
	require.LessOrEqual(t, driver.calls, 2+concurrencyTestWorkers+concurrencyTestWorkers, "no item is dispatched after the stop beyond those in flight")
	require.Equal(t, model.OutcomeScored, rep.Items[0].Outcome["status"])
	require.Equal(t, model.OutcomeScored, rep.Items[1].Outcome["status"])
}

func countRunIDs(rep model.Report) int {
	n := 0
	for _, outcome := range rep.Items {
		if _, ok := outcome.Outcome["runId"]; ok {
			n++
		}
	}
	return n
}
