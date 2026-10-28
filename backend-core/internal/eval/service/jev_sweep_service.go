package service

import (
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	// jevKeyFormat names every Jev ledger call: the sweep, the kind (route or citation batch) and the item or batch.
	jevKeyFormat   = "eval-jev:%s:%s:%s"
	jevKindRoute   = "route"
	jevKindCheck   = "citation"
	jevPairItemFmt = "pair-%d"
	minThreshold   = 0.0
	maxThreshold   = 1.0
	msPerDuration  = float64(time.Millisecond)
)

// JevSweepService measures Jev on the golden set offline (spike 4b): each item is routed once and every threshold
// is evaluated from that one decision, so a sweep costs one Jev call per item.
type JevSweepService interface {
	// Sweep routes every item once and scores the router at each threshold. A refusal (a fallback decider, a budget
	// stop, any failed call) returns an empty result: no partial table that looks like a result.
	Sweep(ctx context.Context, items []model.Item, thresholds []float64) (model.SweepResult, error)
	// CitationAgreement asks Jev about every pair and the judge about the same pair, then counts how often they
	// agree at each CORE_CHAT_CITATION_FLAG_BELOW of model.CitationFlagGrid.
	CitationAgreement(ctx context.Context, pairs []model.Pair) (model.CitationAgreement, error)
}

// SweepDeps: Decider is what production would use for role decision; Decision is that role's resolved model, named
// on the ledger rows; Route carries the Agent's instructions and KB name, the other inputs production sends.
type SweepDeps struct {
	Decider   chatservice.Decider
	Judge     Judge
	Gate      BudgetGate
	Ledger    LedgerRecorder
	Decision  llmmodel.ResolvedModel
	Route     chatservice.RouteInput
	BatchSize int
	Now       func() time.Time
}

type JevSweepServiceImpl struct {
	deps  SweepDeps
	judge Judge
	id    uuid.UUID
}

func NewJevSweepService(deps SweepDeps) JevSweepService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &JevSweepServiceImpl{deps: deps, judge: newGuardedJudge(deps.Judge, deps.Gate), id: uuid.New()}
}

// routed is one cached Jev decision.
type routed struct {
	item     model.Item
	decision chatservice.RouteDecision
}

func (s *JevSweepServiceImpl) Sweep(ctx context.Context, items []model.Item, thresholds []float64) (model.SweepResult, error) {
	if err := checkThresholds(thresholds); err != nil {
		return model.SweepResult{}, err
	}
	decisions := make([]routed, 0, len(items))
	latencies := make([]float64, 0, len(items))
	for _, item := range items {
		decision, elapsed, err := s.route(ctx, item)
		if err != nil {
			return model.SweepResult{}, err
		}
		decisions = append(decisions, routed{item: item, decision: decision})
		latencies = append(latencies, float64(elapsed)/msPerDuration)
	}
	points := make([]model.RoutePoint, 0, len(thresholds))
	for _, threshold := range thresholds {
		points = append(points, routePoint(decisions, threshold))
	}
	return model.SweepResult{
		Items: len(items), Route: points,
		LatencyMs: model.Latency{P50: percentile(latencies, percentileMedian), P95: percentile(latencies, percentileP95)},
	}, nil
}

func checkThresholds(thresholds []float64) error {
	if len(thresholds) == 0 {
		return fmt.Errorf("%w: the sweep needs at least one threshold", errors.ErrEvalUsage)
	}
	for _, threshold := range thresholds {
		if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < minThreshold || threshold > maxThreshold {
			return fmt.Errorf("%w: threshold %v is outside [0, 1]", errors.ErrEvalUsage, threshold)
		}
	}
	return nil
}

// route is one gated, timed, ledgered Jev call. A decision that is not calibrated ends the sweep at once: the
// chat.fast fallback never calibrates, and a threshold sweep of its confidences would be meaningless.
func (s *JevSweepServiceImpl) route(ctx context.Context, item model.Item) (chatservice.RouteDecision, time.Duration, error) {
	if err := s.deps.Gate.CheckDaily(ctx); err != nil {
		return chatservice.RouteDecision{}, 0, err
	}
	input := s.deps.Route
	input.Question = item.Question // the scored question, as the run's router reads the newest user text
	started := s.deps.Now()
	decision, usage, callErr := s.deps.Decider.Route(ctx, input)
	elapsed := s.deps.Now().Sub(started)
	if err := s.record(ctx, jevKindRoute, item.ID, usage, callErr, elapsed); err != nil {
		return chatservice.RouteDecision{}, 0, err
	}
	if callErr != nil {
		return chatservice.RouteDecision{}, 0, callErr
	}
	if !decision.Calibrated {
		return chatservice.RouteDecision{}, 0, errors.ErrEvalSweepNeedsSystemOne
	}
	return decision, elapsed, nil
}

// record puts one Jev call on the ledger, also a failed one: the provider charged for it.
func (s *JevSweepServiceImpl) record(ctx context.Context, kind, name string, usage genkitx.Usage, callErr error, elapsed time.Duration) error {
	providerID := s.deps.Decision.ProviderID
	call := usageservice.LedgerCall{
		CallKey:    fmt.Sprintf(jevKeyFormat, s.id, kind, name),
		ProviderID: &providerID, Provider: string(s.deps.Decision.ProviderKind), ModelRef: s.deps.Decision.ModelRef,
		Role: string(llmmodel.RoleDecision), Usage: usage, KeyOwnerTenantID: s.deps.Decision.ProviderTenantID, Duration: elapsed,
	}
	if callErr != nil {
		call.ErrorCode = string(errors.CodeOf(genkitx.ToAppError(callErr)))
	}
	_, recorded, err := s.deps.Ledger.Record(ctx, call)
	if err != nil {
		return err
	}
	if !recorded {
		return fmt.Errorf("%w: Jev spend would not be ledgered (the provider key belongs to an org)", errors.ErrEvalBudgetRefused)
	}
	return nil
}

// routePoint evaluates the cached decisions at one threshold with the run's own rule (chat/service router.go).
func routePoint(decisions []routed, threshold float64) model.RoutePoint {
	point := model.RoutePoint{Threshold: threshold}
	fastItems := 0
	for _, r := range decisions {
		legit := fastRoute(r.item)
		if legit {
			fastItems++
		}
		if !takesFastPath(r.decision, threshold) {
			continue
		}
		point.FastTaken++
		if legit {
			point.FastCorrect++
		} else {
			point.KBMisrouted++
		}
	}
	if point.FastTaken > 0 {
		point.Precision = float64(point.FastCorrect) / float64(point.FastTaken)
	}
	if fastItems > 0 {
		point.A1A4Recall = float64(point.FastCorrect) / float64(fastItems)
	}
	return point
}

func takesFastPath(decision chatservice.RouteDecision, threshold float64) bool {
	return decision.Calibrated && decision.Confidence >= threshold &&
		(decision.Route == chatservice.RouteSmalltalk || decision.Route == chatservice.RouteOutOfScope)
}

// fastRoute reports whether the fast path is the right one for the item: A1 and A4 need no retrieval.
func fastRoute(item model.Item) bool {
	return item.Category == model.CategoryNoRetrieval || item.Category == model.CategoryOutOfScope
}

func (s *JevSweepServiceImpl) CitationAgreement(ctx context.Context, pairs []model.Pair) (model.CitationAgreement, error) {
	if len(pairs) == 0 {
		return model.CitationAgreement{}, fmt.Errorf("%w: the citation sweep needs at least one pair", errors.ErrEvalUsage)
	}
	probabilities, err := s.askJev(ctx, pairs)
	if err != nil {
		return model.CitationAgreement{}, err
	}
	supported, err := s.askJudge(ctx, pairs)
	if err != nil {
		return model.CitationAgreement{}, err
	}
	agreement := model.CitationAgreement{Pairs: len(pairs), Supported: countTrue(supported)}
	for _, below := range model.CitationFlagGrid() {
		agreement.Points = append(agreement.Points, citationPoint(below, probabilities, supported))
	}
	return agreement, nil
}

// askJev sends the pairs in batches of BatchSize, like the run's citation check, and returns one probability each.
func (s *JevSweepServiceImpl) askJev(ctx context.Context, pairs []model.Pair) ([]float64, error) {
	probabilities := make([]float64, 0, len(pairs))
	for start, batch := 0, 0; start < len(pairs); start, batch = start+s.deps.BatchSize, batch+1 {
		end := min(start+s.deps.BatchSize, len(pairs))
		if err := s.deps.Gate.CheckDaily(ctx); err != nil {
			return nil, err
		}
		asked := make([]chatservice.CitationPair, 0, end-start)
		for _, pair := range pairs[start:end] {
			asked = append(asked, chatservice.CitationPair{Claim: pair.Claim, Evidence: pair.Evidence})
		}
		began := s.deps.Now()
		answers, usage, callErr := s.deps.Decider.CheckCitations(ctx, asked)
		if err := s.record(ctx, jevKindCheck, fmt.Sprint(batch), usage, callErr, s.deps.Now().Sub(began)); err != nil {
			return nil, err
		}
		if callErr != nil {
			return nil, callErr
		}
		if len(answers) != len(asked) {
			return nil, errors.ErrInternalError.WithCause(fmt.Errorf("jev answered %d probabilities for %d pairs", len(answers), len(asked)))
		}
		probabilities = append(probabilities, answers...)
	}
	return probabilities, nil
}

// askJudge asks the independent judge about each pair alone: its score at or over JudgeSupportedAt means supported.
func (s *JevSweepServiceImpl) askJudge(ctx context.Context, pairs []model.Pair) ([]bool, error) {
	supported := make([]bool, len(pairs))
	for i, pair := range pairs {
		scoped := WithJudgeScope(ctx, JudgeScope{EvalRunID: s.id, ItemID: fmt.Sprintf(jevPairItemFmt, i), Repeat: 1})
		score, _, err := s.judge.CitationPrecision(scoped, []model.Pair{pair})
		if err != nil {
			return nil, err
		}
		supported[i] = score >= model.JudgeSupportedAt
	}
	return supported, nil
}

func countTrue(values []bool) int {
	return len(slices.DeleteFunc(slices.Clone(values), func(v bool) bool { return !v }))
}

// flagTally counts how one flag threshold lines up with the judge's verdicts.
type flagTally struct{ flagged, agree, falseFlags, missed, supported, unsupported int }

// add takes one pair: a flag is right exactly when the judge says unsupported.
func (t *flagTally) add(flagged, supported bool) {
	if flagged {
		t.flagged++
	}
	if flagged != supported {
		t.agree++
	}
	if supported {
		t.supported++
	} else {
		t.unsupported++
	}
	switch {
	case flagged && supported:
		t.falseFlags++
	case !flagged && !supported:
		t.missed++
	}
}

func rate(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}

// citationPoint counts, for one CORE_CHAT_CITATION_FLAG_BELOW, how often Jev's flag matches the judge's verdict.
func citationPoint(below float64, probabilities []float64, supported []bool) model.CitationPoint {
	var tally flagTally
	for i, probability := range probabilities {
		tally.add(probability < below, supported[i])
	}
	return model.CitationPoint{
		FlagBelow: below, Flagged: tally.flagged, Agreement: rate(tally.agree, len(probabilities)),
		FalseFlagRate: rate(tally.falseFlags, tally.supported), MissedFlagRate: rate(tally.missed, tally.unsupported),
	}
}
