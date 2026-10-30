package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	platformretry "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const (
	defaultRepeats = 1
	// raiseTodayHint names the existing coordinator override; the runner has no flag that changes a limit (R8).
	raiseTodayHint  = "ask the coordinator to use the raise-today override (POST /api/v1/budget/raise-today) and run again"
	maxRunKey       = "eval.max_run_usd"
	reasonSeparator = "; "
	noPriceReason   = "judge model has no price"
)

// RunnerService scores the golden set through core's real chat API.
type RunnerService interface {
	Estimate(ctx context.Context, in model.EstimateInput) (model.Estimate, error)
	Run(ctx context.Context, in model.RunInput) (model.Report, error)
}

// ChatDriver is the real HTTP API, a black box (client.ChatClient).
type ChatDriver interface {
	Ask(ctx context.Context, orgID, agentID string, conversationID uuid.UUID, text string) (model.Turn, error)
}

// BudgetGate is what the runner reads from the budget domain; the tenant (the eval org) comes from ctx. A thin
// adapter over budgetservice.BudgetService satisfies it.
type BudgetGate interface {
	CheckDaily(ctx context.Context) error
	Status(ctx context.Context) (model.BudgetHeadroom, error)
}

// JudgeChecker is JudgeService.Check: the independence check and the model the estimate is priced for.
type JudgeChecker interface {
	Check(ctx context.Context) (model.JudgeModel, error)
}

// Pricer is usageservice.PriceLookup: USD per million tokens of a platform model.
type Pricer interface {
	PriceFor(ctx context.Context, providerID uuid.UUID, modelRef string) (inPerMTok, outPerMTok float64, ok bool, err error)
}

// UsageReader reads the ledger rows of one run (usage repository).
type UsageReader interface {
	ListByRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]usagemodel.Entry, error)
}

// JudgeSpendReader reads back what one eval run's judge calls cost (eval repository).
type JudgeSpendReader interface {
	JudgeSpend(ctx context.Context, db postgres.DBTX, evalRunID uuid.UUID) (float64, error)
}

// RunnerDeps are the runner's collaborators. JudgeMetrics empty means all four; Now and NewID default to the clock
// and uuid.New.
type RunnerDeps struct {
	Driver       ChatDriver
	Judge        Judge
	JudgeCheck   JudgeChecker
	Pricer       Pricer
	Gate         BudgetGate
	Usage        UsageReader
	JudgeSpend   JudgeSpendReader
	DB           postgres.DBTX
	Cfg          config.EvalConfig
	JudgeMetrics []string
	Now          func() time.Time
	NewID        func() uuid.UUID
	// Sleep and Rand shape the backoff between an item's retries; they default to a context-aware sleep and
	// math/rand (tests inject both).
	Sleep func(context.Context, time.Duration) error
	Rand  func() float64
}

type RunnerServiceImpl struct {
	deps      RunnerDeps
	retry     platformretry.Policy
	judge     Judge
	estimator Estimator
}

func NewRunnerService(deps RunnerDeps) RunnerService {
	if len(deps.JudgeMetrics) == 0 {
		deps.JudgeMetrics = model.JudgeMetrics
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.NewID == nil {
		deps.NewID = uuid.New
	}
	return &RunnerServiceImpl{deps: deps, retry: itemRetryPolicy(deps), judge: newGuardedJudge(deps.Judge, deps.Gate), estimator: NewEstimator(deps.Cfg)}
}

// itemRetryPolicy is the backoff between an item's retries; MaxAttempts is unused (the runner counts ItemRetries).
func itemRetryPolicy(deps RunnerDeps) platformretry.Policy {
	policy := platformretry.NewPolicy(config.RetryConfig{BaseDelay: deps.Cfg.ItemRetryBaseDelay, MaxDelay: deps.Cfg.ItemRetryMaxDelay})
	if deps.Sleep != nil {
		policy.Sleep = deps.Sleep
	}
	if deps.Rand != nil {
		policy.Rand = deps.Rand
	}
	return policy
}

func (s *RunnerServiceImpl) Estimate(ctx context.Context, in model.EstimateInput) (model.Estimate, error) {
	judged, err := s.deps.JudgeCheck.Check(ctx)
	if err != nil {
		return model.Estimate{}, err
	}
	return s.estimate(ctx, judged, in)
}

// estimate is Chat + Judge (R8). A judge model with no price is a refusal: the estimate is never guessed.
func (s *RunnerServiceImpl) estimate(ctx context.Context, judged model.JudgeModel, in model.EstimateInput) (model.Estimate, error) {
	inPerMTok, outPerMTok, ok, err := s.deps.Pricer.PriceFor(ctx, judged.ProviderID, judged.ModelRef)
	if err != nil {
		return model.Estimate{}, err
	}
	if !ok {
		return model.Estimate{}, refusal(noPriceReason)
	}
	headroom, err := s.deps.Gate.Status(ctx)
	if err != nil {
		return model.Estimate{}, err
	}
	est := model.Estimate{
		ChatUSD:     s.estimator.Chat(in.Items, in.WarmupTurns, in.BaselineRunUSD),
		JudgeUSD:    s.estimator.Judge(in.Items, max(in.Repeats, defaultRepeats), priceFromPerMTok(inPerMTok, outPerMTok)),
		HeadroomUSD: headroom.Remaining(),
	}
	est.TotalUSD = est.ChatUSD + est.JudgeUSD
	est.Reason = s.reasonNotToRun(est)
	est.Fits = est.Reason == ""
	return est, nil
}

func (s *RunnerServiceImpl) reasonNotToRun(est model.Estimate) string {
	var reasons []string
	if est.TotalUSD > s.deps.Cfg.MaxRunUSD {
		reasons = append(reasons, fmt.Sprintf("estimate %.4f USD exceeds %s %.4f", est.TotalUSD, maxRunKey, s.deps.Cfg.MaxRunUSD))
	}
	if est.TotalUSD > est.HeadroomUSD {
		reasons = append(reasons, fmt.Sprintf("estimate %.4f USD exceeds today's remaining platform budget %.4f: %s", est.TotalUSD, est.HeadroomUSD, raiseTodayHint))
	}
	return strings.Join(reasons, reasonSeparator)
}

func refusal(reason string) error { return fmt.Errorf("%w: %s", errors.ErrEvalBudgetRefused, reason) }

// Run checks the judge, estimates and refuses before the first call, then scores the items in order. The gate is
// checked before every chat turn and every judge call; a budget stop ends the loop and the report says so.
func (s *RunnerServiceImpl) Run(ctx context.Context, in model.RunInput) (model.Report, error) {
	judged, err := s.deps.JudgeCheck.Check(ctx)
	if err != nil {
		return model.Report{}, err
	}
	repeats := max(in.Repeats, defaultRepeats)
	est, err := s.estimate(ctx, judged, model.EstimateInput{
		Items: len(in.Items), Repeats: repeats, WarmupTurns: model.WarmupTurns(in.Items), BaselineRunUSD: in.BaselineRunUSD,
	})
	if err != nil {
		return model.Report{}, err
	}
	if !est.Fits {
		return model.Report{}, refusal(est.Reason)
	}
	evalRunID := s.deps.NewID()
	scored, err := s.scoreItems(ctx, evalRunID, in, repeats)
	if err != nil {
		return model.Report{}, err
	}
	report, err := s.buildReport(ctx, evalRunID, in, scored)
	if err != nil {
		return model.Report{}, err
	}
	collectRunPairs(in.CitationPairsOut, scored)
	return report, nil
}

func collectRunPairs(out *[]model.Pair, scored scoredSet) {
	if out == nil || scored.incomplete {
		return
	}
	for _, result := range scoredResults(scored.results) {
		if result.item.Category == model.CategoryDocumentQA || result.item.Category == model.CategoryAggregation {
			*out = append(*out, citationPairs(result.turn)...)
		}
	}
}
