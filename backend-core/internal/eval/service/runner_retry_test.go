package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

const (
	retryBase = 10 * time.Millisecond
	retryMax  = 80 * time.Millisecond
)

// sleepLog records the backoff waits instead of sleeping.
type sleepLog struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (s *sleepLog) sleep(_ context.Context, d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waits = append(s.waits, d)
	return nil
}

func withRetries(retries int, log *sleepLog) runnerOption {
	return func(h *harness) {
		h.deps.Cfg.ItemRetries, h.deps.Cfg.ItemRetryBaseDelay, h.deps.Cfg.ItemRetryMaxDelay = retries, retryBase, retryMax
		h.deps.Sleep, h.deps.Rand = log.sleep, func() float64 { return 1 } // full ceiling: the wait is base x 2^attempt
	}
}

func retryRun(t *testing.T, driver *fakeDriver, retries int, items ...model.Item) (model.Report, *sleepLog) {
	t.Helper()
	l := newFakeLedger()
	log := &sleepLog{}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withMetrics("answerRelevance"), withRetries(retries, log))
	rep, err := r.Run(ctx, model.RunInput{Items: items, Repeats: 1})
	require.NoError(t, err)
	return rep, log
}

// 6.1-9 item 2: B2 lost ids to PROVIDER_UNAVAILABLE and the two reports then scored different ids.
func TestRun_AnItemWhoseChatEndedInAProviderCodeIsAskedAgainWithBackoff(t *testing.T) {
	item := a2Item("g-1")
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, chatCost: 0.02, failedCost: 0.005, fail: map[string]error{item.Question: errors.ErrProviderUnavailable},
		failFirst: map[string]int{item.Question: 2}}
	log := &sleepLog{}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withMetrics("answerRelevance"), withRetries(2, log))
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{item}, Repeats: 1})
	require.NoError(t, err)
	require.Equal(t, 1, rep.Counts.Scored)
	require.Empty(t, rep.SkippedIDs)
	require.Equal(t, 3, driver.calls)
	require.Equal(t, []time.Duration{retryBase, 2 * retryBase}, log.waits, "exponential backoff, capped by the max delay")
	require.InDelta(t, 0.02, rep.Cost.PerRunUSD, 1e-9, "the scored run only")
	require.InDelta(t, 0.01, rep.Cost.RetryCostUSD, 1e-9, "the two failed chats are counted, apart from the per-run cost")
}

func TestRun_AnItemThatKeepsFailingIsSkippedAfterItsRetries(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{chatCost: 0.02, fail: map[string]error{item.Question: errors.ErrDependencyTimeout}}
	rep, log := retryRun(t, driver, 2, item, a2Item("g-2"))
	require.Equal(t, 3+1, driver.calls, "1 attempt + 2 retries, then the next item")
	require.Len(t, log.waits, 2)
	require.Equal(t, []string{"g-1"}, rep.SkippedIDs)
	require.Equal(t, model.OutcomeError, rep.Items[0].Outcome["status"])
	require.Equal(t, string(errors.CodeDependencyTimeout), rep.Items[0].Outcome["errorCode"])
}

func TestRun_OnlyRetryableProviderCodesAreRetried(t *testing.T) {
	for name, err := range map[string]error{"truncated stream": errors.ErrEvalStreamTruncated, "not found": errors.ErrAgentNotFound, "run already active": errors.ErrRunAlreadyActive} {
		t.Run(name, func(t *testing.T) {
			item := a2Item("g-1")
			driver := &fakeDriver{fail: map[string]error{item.Question: err}}
			rep, log := retryRun(t, driver, 2, item)
			require.Equal(t, 1, driver.calls)
			require.Empty(t, log.waits)
			require.Equal(t, []string{"g-1"}, rep.SkippedIDs)
		})
	}
}

func TestRun_ARateLimitedItemIsRetried(t *testing.T) {
	item := a2Item("g-1")
	driver := &fakeDriver{fail: map[string]error{item.Question: errors.ErrRateLimited}, failFirst: map[string]int{item.Question: 1}}
	rep, _ := retryRun(t, driver, 2, item)
	require.Equal(t, 2, driver.calls)
	require.Equal(t, 1, rep.Counts.Scored)
}

func TestRun_AnA3ItemIsRetriedFromItsFirstWarmupTurnInAFreshConversation(t *testing.T) {
	item := followUpItemWithOneWarmupTurn()
	driver := &fakeDriver{fail: map[string]error{item.Question: errors.ErrProviderUnavailable}, failFirst: map[string]int{item.Question: 1}}
	rep, _ := retryRun(t, driver, 1, item)
	require.Equal(t, []string{warmupText, mainQuestion, warmupText, mainQuestion}, driver.asked)
	require.Equal(t, 1, rep.Counts.Scored)
}

func TestRun_ABudgetStopDuringARetryEndsTheRunWithoutAnotherCall(t *testing.T) {
	item := a2Item("g-1")
	l := newFakeLedger()
	driver := &fakeDriver{ledger: l, failedCost: 0.06, fail: map[string]error{item.Question: errors.ErrProviderUnavailable}}
	r := newRunner(t, driver, newLedgeredJudge(l, 0), l, withMetrics("answerRelevance"), withGate(newFakeGate(l, 0.05)), withRetries(2, &sleepLog{}))
	rep, err := r.Run(ctx, model.RunInput{Items: []model.Item{item, a2Item("g-2")}, Repeats: 1})
	require.NoError(t, err)
	require.True(t, rep.Incomplete)
	require.Equal(t, 1, driver.calls, "the failed attempt crossed the cap; the retry is refused before it is made")
	require.Equal(t, model.OutcomeSkippedBudget, rep.Items[0].Outcome["status"])
	require.Equal(t, model.OutcomeSkippedNotRun, rep.Items[1].Outcome["status"])
}
