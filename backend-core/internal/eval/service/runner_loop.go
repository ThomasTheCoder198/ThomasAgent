package service

import (
	"context"
	stderrors "errors"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	platformretry "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

// runCost is the sum of one chat run's ledger rows: priced cost, rows without a price, how the priced ones were
// priced, and the token counts the cached share is built from.
type runCost struct {
	usd                       float64
	unpriced                  int
	provider, price           int
	inputTokens, cachedTokens int64
}

func (c *runCost) add(entries []usagemodel.Entry) {
	for _, entry := range entries {
		c.inputTokens += entry.InputTokens
		c.cachedTokens += entry.CachedTokens
		switch {
		case entry.CostUSD == nil:
			c.unpriced++
		case entry.CostSource == usagemodel.CostSourceProvider:
			c.provider++
			c.usd += *entry.CostUSD
		default:
			c.price++
			c.usd += *entry.CostUSD
		}
	}
}

// itemResult is everything the report needs from one item. judge maps a metric to its score per repeat.
type itemResult struct {
	item      model.Item
	status    string
	errCode   string
	turn      model.Turn
	cost      runCost
	warmupUSD float64
	retryUSD  float64
	judge     map[string][]float64
}

type scoredSet struct {
	results    []itemResult
	incomplete bool
}

// isBudgetStop is a daily or per-run budget refusal, from the gate or from the server: the only errors that end the
// loop. Anything else fails one item and the loop goes on.
func isBudgetStop(err error) bool {
	return stderrors.Is(err, errors.ErrBudgetDailyExceeded) || stderrors.Is(err, errors.ErrRunBudgetExceeded)
}

// scoreItems scores the items with at most Cfg.Concurrency in flight. Results are stored by input index, so the
// report order never depends on which item finishes first. A budget stop ends dispatch: items in flight finish (the
// gate is read before each of their calls, so none starts after the refusal) and items never started are reported not
// run. An infrastructure failure of the runner itself ends dispatch too and is returned.
func (s *RunnerServiceImpl) scoreItems(ctx context.Context, evalRunID uuid.UUID, in model.RunInput, repeats int) (scoredSet, error) {
	results := make([]itemResult, len(in.Items))
	started := make([]bool, len(in.Items))
	var (
		next     atomic.Int64
		stop     atomic.Bool
		wg       sync.WaitGroup
		firstErr error
		errOnce  sync.Once
	)
	for range min(max(s.deps.Cfg.Concurrency, 1), len(in.Items)) {
		wg.Go(func() {
			for !stop.Load() {
				i := int(next.Add(1)) - 1
				if i >= len(in.Items) {
					return
				}
				started[i] = true
				result, err := s.scoreItem(ctx, evalRunID, in, in.Items[i], repeats)
				if err != nil {
					errOnce.Do(func() { firstErr = err })
					stop.Store(true)
					return
				}
				results[i] = result
				if result.status == model.OutcomeSkippedBudget {
					stop.Store(true)
				}
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		return scoredSet{}, firstErr
	}
	out := scoredSet{results: results}
	for i := range results {
		if !started[i] {
			results[i] = itemResult{item: in.Items[i], status: model.OutcomeSkippedNotRun}
		}
		out.incomplete = out.incomplete || results[i].status == model.OutcomeSkippedBudget
	}
	return out, nil
}

// attempt is one pass over an item's chat: the warm-up turns of an A3 item, then the scored question.
type attempt struct {
	turn      model.Turn
	warmupUSD float64
	// spentUSD is the ledger cost of every chat run the attempt made, a failed one included.
	spentUSD float64
}

// scoreItem asks the item and judges the answer. A budget stop anywhere gives skipped_budget (an item whose chat
// finished but whose judge calls were refused is not scored); another judge failure gives error. Only an infrastructure
// failure of the runner itself returns an error.
func (s *RunnerServiceImpl) scoreItem(ctx context.Context, evalRunID uuid.UUID, in model.RunInput, item model.Item, repeats int) (itemResult, error) {
	result, err := s.askItem(ctx, in, item)
	if err != nil || result.status != "" {
		return result, err
	}
	judged := result.turn
	if in.ScoreRegenerated && judged.Regenerated != "" {
		judged.Answer = judged.Regenerated
	}
	if result.judge, err = s.judgeItem(ctx, evalRunID, item, judged, repeats); err != nil {
		return failure(result, err), nil
	}
	result.status = model.OutcomeScored
	return result, nil
}

// askItem asks the item until it has a clean answer, retrying a provider failure or a degraded answer (R-8p, R-8q) up
// to Cfg.ItemRetries times. A result with a status is final: error, skipped_budget, or skipped_degraded (an answer still
// degraded after the retries, never judged). An empty status is an answer ready to judge.
func (s *RunnerServiceImpl) askItem(ctx context.Context, in model.RunInput, item model.Item) (itemResult, error) {
	result := itemResult{item: item}
	for retry := 0; ; retry++ {
		att, err, infra := s.attempt(ctx, in, item)
		if infra != nil {
			return itemResult{}, infra
		}
		code, isDegraded := degradedCode(att.turn)
		if err == nil && !isDegraded {
			result.turn, result.warmupUSD = att.turn, att.warmupUSD
			if result.cost, infra = s.runCost(ctx, att.turn.RunID); infra != nil {
				return itemResult{}, infra
			}
			return result, nil
		}
		result.retryUSD += att.spentUSD
		if settled, done := settleFailed(result, att.turn, err, code, retry >= s.deps.Cfg.ItemRetries); done {
			return settled, nil
		}
		if err := s.retryWait(ctx, retry); err != nil {
			return failure(result, err), nil
		}
	}
}

// settleFailed is the final outcome of a failed (err) or degraded (code) attempt, or false when the item is asked again:
// a degraded answer is retried until the last attempt, a failed chat only while its code is retryable.
func settleFailed(result itemResult, turn model.Turn, err error, code errors.Code, last bool) (itemResult, bool) {
	switch {
	case err == nil && last:
		result.turn, result.status, result.errCode = turn, model.OutcomeSkippedDegraded, string(code)
		return result, true
	case err != nil && (last || !retryableChat(err)):
		return failure(result, err), true
	}
	return result, false
}

// attempt runs the item's turns in a fresh conversation, so a retry never inherits the failed turn's history. The
// first error is the chat's; the second is a failure to read the ledger.
func (s *RunnerServiceImpl) attempt(ctx context.Context, in model.RunInput, item model.Item) (attempt, error, error) {
	var att attempt
	conversation := uuid.New()
	for _, text := range item.WarmupTexts() {
		turn, err := s.ask(ctx, in, conversation, text)
		warm, infra := s.spent(ctx, turn.RunID)
		att.spentUSD += warm.usd
		if infra != nil || err != nil {
			return att, err, infra
		}
		att.warmupUSD += warm.usd
	}
	turn, err := s.ask(ctx, in, conversation, item.Question)
	spent, infra := s.spent(ctx, turn.RunID)
	att.spentUSD += spent.usd
	att.turn = turn
	return att, err, infra
}

// spent is the ledger cost of a run id; a turn that never started a run (no id) costs nothing.
func (s *RunnerServiceImpl) spent(ctx context.Context, runID uuid.UUID) (runCost, error) {
	if runID == uuid.Nil {
		return runCost{}, nil
	}
	return s.runCost(ctx, runID)
}

// retryWait is the backoff (with jitter) before the next attempt of an item; it ends early with the context.
func (s *RunnerServiceImpl) retryWait(ctx context.Context, retry int) error {
	return s.retry.Sleep(ctx, platformretry.Backoff(s.retry, retry))
}

// retryableChat is a chat that ended in a provider-side code worth asking again; every other failure (and any budget
// stop) is final. Deliberately narrower than platform retry.IsRetryable, which also retries a busy conversation.
func retryableChat(err error) bool {
	return retryableCode(errors.CodeOf(errors.Normalize(err)))
}

// degradedCode is the first retryable provider code among the final turn's tool errors: the turn finished, but a tool
// call inside it (kb_search) failed, so the answer was built on less evidence and would score the provider, not the
// system (R-8q). Warm-up turns are not checked; only the scored answer is.
func degradedCode(turn model.Turn) (errors.Code, bool) {
	for _, code := range turn.ToolErrorCodes {
		if retryableCode(code) {
			return code, true
		}
	}
	return "", false
}

func retryableCode(code errors.Code) bool {
	return slices.Contains(retryableChatCodes, code)
}

// retryableChatCodes include RAGX_UNAVAILABLE: core reports a ragx 5xx (a provider failure inside ragx's search) as
// that code, not as PROVIDER_UNAVAILABLE.
var retryableChatCodes = []errors.Code{errors.CodeProviderUnavailable, errors.CodeDependencyTimeout, errors.CodeRateLimited, errors.CodeRagxUnavailable, errors.CodeLLMProviderUnreachable}

func failure(result itemResult, err error) itemResult {
	if isBudgetStop(err) {
		result.status = model.OutcomeSkippedBudget
		return result
	}
	result.status = model.OutcomeError
	result.errCode = string(errors.CodeOf(errors.Normalize(err)))
	return result
}

// ask is one chat turn behind the gate: the check runs before the call, never after it.
func (s *RunnerServiceImpl) ask(ctx context.Context, in model.RunInput, conversation uuid.UUID, text string) (model.Turn, error) {
	if err := s.deps.Gate.CheckDaily(ctx); err != nil {
		return model.Turn{}, err
	}
	return s.deps.Driver.Ask(ctx, in.OrgID, in.AgentID, conversation, text)
}

// runCost reads the ledger rows of that run id only, so judge rows (no run) can never be part of it (R7).
func (s *RunnerServiceImpl) runCost(ctx context.Context, runID uuid.UUID) (runCost, error) {
	entries, err := s.deps.Usage.ListByRun(ctx, s.deps.DB, runID)
	if err != nil {
		return runCost{}, err
	}
	var cost runCost
	cost.add(entries)
	return cost, nil
}
