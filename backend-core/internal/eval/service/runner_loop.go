package service

import (
	"context"
	stderrors "errors"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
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

func (s *RunnerServiceImpl) scoreItems(ctx context.Context, evalRunID uuid.UUID, in model.RunInput, repeats int) (scoredSet, error) {
	out := scoredSet{}
	for i, item := range in.Items {
		result, err := s.scoreItem(ctx, evalRunID, in, item, repeats)
		if err != nil {
			return scoredSet{}, err
		}
		out.results = append(out.results, result)
		if result.status == model.OutcomeSkippedBudget {
			out.incomplete = true
			for _, rest := range in.Items[i+1:] {
				out.results = append(out.results, itemResult{item: rest, status: model.OutcomeSkippedNotRun})
			}
			break
		}
	}
	return out, nil
}

// scoreItem replays the warm-up turns of an A3 item, asks the scored question and judges it. A budget stop anywhere
// gives skipped_budget (an item whose chat finished but whose judge calls were refused is not scored); another
// failure gives error. Only an infrastructure failure of the runner itself returns an error.
func (s *RunnerServiceImpl) scoreItem(ctx context.Context, evalRunID uuid.UUID, in model.RunInput, item model.Item, repeats int) (itemResult, error) {
	result := itemResult{item: item}
	conversation := uuid.New()
	for _, text := range item.WarmupTexts() {
		turn, err := s.ask(ctx, in, conversation, text)
		if err != nil {
			return failure(result, err), nil
		}
		warm, err := s.runCost(ctx, turn.RunID)
		if err != nil {
			return itemResult{}, err
		}
		result.warmupUSD += warm.usd
	}
	turn, err := s.ask(ctx, in, conversation, item.Question)
	if err != nil {
		return failure(result, err), nil
	}
	result.turn = turn
	if result.cost, err = s.runCost(ctx, turn.RunID); err != nil {
		return itemResult{}, err
	}
	if result.judge, err = s.judgeItem(ctx, evalRunID, item, turn, repeats); err != nil {
		return failure(result, err), nil
	}
	result.status = model.OutcomeScored
	return result, nil
}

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
