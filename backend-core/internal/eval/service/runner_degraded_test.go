package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

// degradedRun runs the items with the driver and returns the report, the backoff waits and the judge.
func degradedRun(t *testing.T, driver *fakeDriver, retries int, items ...model.Item) (model.Report, *sleepLog, *ledgeredJudge) {
	t.Helper()
	l := newFakeLedger()
	driver.ledger = l
	judge := newLedgeredJudge(l, 0)
	log := &sleepLog{}
	r := newRunner(t, driver, judge, l, withMetrics("answerRelevance"), withRetries(retries, log))
	rep, err := r.Run(ctx, model.RunInput{Items: items, Repeats: 1})
	require.NoError(t, err)
	return rep, log, judge
}

// R-8q: B2's quality drop came from chats that finished with fewer sources because kb_search failed inside the turn.
func TestRun_AnItemWhoseFinalTurnHadARetryableToolErrorIsAskedAgain(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{chatCost: 0.02, toolErrors: map[string][]errors.Code{item.Question: {errors.CodeProviderUnavailable}},
		toolErrorsFirst: map[string]int{item.Question: 1}}
	rep, log, _ := degradedRun(t, driver, 2, item)
	require.Equal(t, 1, rep.Counts.Scored)
	require.Zero(t, rep.Counts.SkippedDegraded)
	require.Equal(t, 2, driver.calls)
	require.Equal(t, []time.Duration{retryBase}, log.waits)
	require.InDelta(t, 0.02, rep.Cost.PerRunUSD, 1e-9, "the clean run only")
	require.InDelta(t, 0.02, rep.Cost.RetryCostUSD, 1e-9, "the degraded attempt is counted apart")
}

func TestRun_AnItemStillDegradedAfterItsRetriesIsSkippedDegradedAndNeverJudged(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{chatCost: 0.02, toolErrors: map[string][]errors.Code{item.Question: {errors.CodeDependencyTimeout}}}
	rep, log, judge := degradedRun(t, driver, 2, item, a2Item("g-2"))
	require.Equal(t, 3+1, driver.calls, "1 attempt + 2 retries, then the next item")
	require.Len(t, log.waits, 2)
	require.Equal(t, []string{"g-1"}, rep.SkippedIDs)
	require.Equal(t, model.OutcomeSkippedDegraded, rep.Items[0].Outcome["status"])
	require.Equal(t, string(errors.CodeDependencyTimeout), rep.Items[0].Outcome["errorCode"])
	require.Equal(t, 1, rep.Counts.SkippedDegraded)
	require.Equal(t, 1, rep.Counts.Scored)
	require.False(t, rep.Incomplete, "a degraded item is not a budget stop")
	require.Equal(t, 1, judge.calls, "only g-2 is judged")
	require.InDelta(t, 0.06, rep.Cost.RetryCostUSD, 1e-9, "all three degraded attempts stay visible")
}

func TestRun_ARateLimitedToolErrorIsRetriedToo(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{toolErrors: map[string][]errors.Code{item.Question: {errors.CodeRateLimited}}, toolErrorsFirst: map[string]int{item.Question: 1}}
	rep, _, _ := degradedRun(t, driver, 2, item)
	require.Equal(t, 2, driver.calls)
	require.Equal(t, 1, rep.Counts.Scored)
}

// A provider failure inside ragx reaches core as a ragx 5xx, which core reports as RAGX_UNAVAILABLE (platform/ragx
// responseError): this is the kb_search failure that degraded the B2 repeat run.
func TestRun_ARagxUnavailableToolErrorIsRetriedToo(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{toolErrors: map[string][]errors.Code{item.Question: {errors.CodeRagxUnavailable}}, toolErrorsFirst: map[string]int{item.Question: 1}}
	rep, _, _ := degradedRun(t, driver, 2, item)
	require.Equal(t, 2, driver.calls)
	require.Equal(t, 1, rep.Counts.Scored)
}

func TestRun_ANonRetryableToolErrorIsScoredAsItIs(t *testing.T) {
	for name, code := range map[string]errors.Code{"cancelled": "CANCELLED", "validation": errors.CodeValidationFailed} {
		t.Run(name, func(t *testing.T) {
			item := a2Item("g-1")
			driver := &fakeDriver{toolErrors: map[string][]errors.Code{item.Question: {code}}}
			rep, log, _ := degradedRun(t, driver, 2, item)
			require.Equal(t, 1, driver.calls)
			require.Empty(t, log.waits)
			require.Equal(t, 1, rep.Counts.Scored)
		})
	}
}

func TestRun_WithoutRetriesADegradedItemIsSkippedAfterOneAttempt(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{toolErrors: map[string][]errors.Code{item.Question: {errors.CodeProviderUnavailable}}}
	rep, log, _ := degradedRun(t, driver, 0, item)
	require.Equal(t, 1, driver.calls)
	require.Empty(t, log.waits)
	require.Equal(t, model.OutcomeSkippedDegraded, rep.Items[0].Outcome["status"])
	require.Equal(t, 1, rep.Counts.SkippedDegraded)
}

// "Final turn": a tool error in a replayed warm-up turn of an A3 item does not degrade the scored answer.
func TestRun_AToolErrorInAWarmupTurnDoesNotDegradeTheItem(t *testing.T) {
	item := followUpItemWithOneWarmupTurn()
	driver := &fakeDriver{toolErrors: map[string][]errors.Code{warmupText: {errors.CodeProviderUnavailable}}}
	rep, _, _ := degradedRun(t, driver, 2, item)
	require.Equal(t, []string{warmupText, mainQuestion}, driver.asked)
	require.Equal(t, 1, rep.Counts.Scored)
}
