package service

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	greeting     = "xin chao"
	weather      = "thoi tiet"
	leaveQuery   = "nghi phep may ngay"
	sweepAgentIn = "Tro ly nhan su"
)

// fakeDecider answers by question and never calls a model. It is used by pointer so calls and inputs are kept.
type fakeDecider struct {
	mu        sync.Mutex
	routes    map[string]chatservice.RouteDecision
	citations []float64 // support probability per pair, in order
	calls     int
	inputs    []chatservice.RouteInput
	checks    int
	usage     genkitx.Usage
}

func (d *fakeDecider) Route(_ context.Context, in chatservice.RouteInput) (chatservice.RouteDecision, genkitx.Usage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	d.inputs = append(d.inputs, in)
	return d.routes[in.Question], d.usage, nil
}

func (d *fakeDecider) CheckCitations(_ context.Context, pairs []chatservice.CitationPair) ([]float64, genkitx.Usage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	start := d.checks * 2 // the fixture's BatchSize
	d.checks++
	return d.citations[start : start+len(pairs)], d.usage, nil
}

func sweepItems() []model.Item {
	return []model.Item{
		{ID: "g-1", Category: model.CategoryNoRetrieval, Question: greeting},
		{ID: "g-2", Category: model.CategoryOutOfScope, Question: weather},
		{ID: "g-3", Category: model.CategoryDocumentQA, Question: leaveQuery},
	}
}

func threeRoutes() map[string]chatservice.RouteDecision {
	return map[string]chatservice.RouteDecision{
		greeting:   {Route: "smalltalk", Confidence: 0.99, Calibrated: true},
		weather:    {Route: "out_of_scope", Confidence: 0.70, Calibrated: true},
		leaveQuery: {Route: "smalltalk", Confidence: 0.82, Calibrated: true}, // a KB question misread
	}
}

// scriptedJudge answers CitationPrecision by claim.
type scriptedJudge struct {
	Judge
	mu     sync.Mutex
	byText map[string]float64
	calls  int
}

func (j *scriptedJudge) CitationPrecision(_ context.Context, pairs []model.Pair) (float64, genkitx.Usage, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls++
	return j.byText[pairs[0].Claim], genkitx.Usage{}, nil
}

// steppingClock advances by step on every read, so a call that reads it twice lasts exactly step.
type steppingClock struct {
	at   time.Time
	step time.Duration
}

func (c *steppingClock) Now() time.Time {
	c.at = c.at.Add(c.step)
	return c.at
}

type sweepFixture struct {
	ledger *fakeLedger
	gate   *fakeGate
	judge  *scriptedJudge
	clock  *steppingClock
}

func newSweepFixture() *sweepFixture {
	ledger := newFakeLedger()
	return &sweepFixture{ledger: ledger, gate: newFakeGate(ledger, 1000), judge: &scriptedJudge{byText: map[string]float64{}},
		clock: &steppingClock{at: time.Unix(0, 0), step: 100 * time.Millisecond}}
}

func (f *sweepFixture) service(d chatservice.Decider) JevSweepService {
	return NewJevSweepService(SweepDeps{
		Decider: d, Judge: f.judge, Gate: f.gate, Ledger: f.ledger, Decision: resolvedModel("typesafe/jev", llmmodel.CapabilityDecision),
		Route: chatservice.RouteInput{AgentInstructions: sweepAgentIn, KBName: "kb-eval"}, BatchSize: 2, Now: f.clock.Now,
	})
}

func newSweep(d chatservice.Decider) JevSweepService { return newSweepFixture().service(d) }

func sweepCtx() context.Context { return tenant.WithID(context.Background(), evalOrg) }

func pointAt(points []model.RoutePoint, threshold float64) model.RoutePoint {
	for _, p := range points {
		if p.Threshold == threshold {
			return p
		}
	}
	return model.RoutePoint{}
}

func TestSweep_PrecisionAndRecallPerThreshold(t *testing.T) {
	d := &fakeDecider{routes: threeRoutes()}
	res, err := newSweep(d).Sweep(sweepCtx(), sweepItems(), []float64{0.6, 0.85, 0.9})
	require.NoError(t, err)
	at := func(th float64) model.RoutePoint { return pointAt(res.Route, th) }
	require.Equal(t, 3, at(0.6).FastTaken)
	require.Equal(t, 1, at(0.6).KBMisrouted)
	require.Equal(t, 2, at(0.6).FastCorrect)
	require.InDelta(t, 2.0/3.0, at(0.6).Precision, 1e-9)
	require.InDelta(t, 1.0, at(0.6).A1A4Recall, 1e-9)
	require.Equal(t, 1, at(0.85).FastTaken)
	require.InDelta(t, 1.0, at(0.85).Precision, 1e-9)
	require.InDelta(t, 0.5, at(0.85).A1A4Recall, 1e-9)
	require.Zero(t, at(0.85).KBMisrouted)
	require.Equal(t, 3, d.calls, "one Jev call per item however many thresholds")
}

func TestSweep_AnUnusedFastRouteReportsZeroPrecisionNotNaN(t *testing.T) {
	d := &fakeDecider{routes: threeRoutes()}
	res, err := newSweep(d).Sweep(sweepCtx(), sweepItems(), []float64{0.999})
	require.NoError(t, err)
	require.Zero(t, res.Route[0].FastTaken)
	require.Zero(t, res.Route[0].Precision)
}

func TestSweep_ForcesNoChatFallbackDecider(t *testing.T) {
	// the chat.fast fallback decider never calibrates (decider.go:161-174), so its confidences mean nothing for a threshold sweep
	d := &fakeDecider{routes: map[string]chatservice.RouteDecision{greeting: {Route: "smalltalk", Confidence: 0.99, Calibrated: false}}}
	res, err := newSweep(d).Sweep(sweepCtx(), sweepItems(), []float64{0.6, 0.85})
	require.ErrorContains(t, err, "sweep needs the systemone decider")
	require.ErrorIs(t, err, errors.ErrEvalSweepNeedsSystemOne)
	require.Empty(t, res.Route)
	require.Equal(t, 1, d.calls)
}

func TestSweep_RoutesWhatProductionSends(t *testing.T) {
	d := &fakeDecider{routes: threeRoutes()}
	_, err := newSweep(d).Sweep(sweepCtx(), sweepItems(), []float64{0.6})
	require.NoError(t, err)
	require.Equal(t, chatservice.RouteInput{Question: greeting, AgentInstructions: sweepAgentIn, KBName: "kb-eval"}, d.inputs[0])
}

func TestSweep_ReportsRouteLatencyAndLedgersEveryCall(t *testing.T) {
	f := newSweepFixture()
	cost := 0.001
	d := &fakeDecider{routes: threeRoutes(), usage: genkitx.Usage{InputTokens: 50, OutputTokens: 5, CostUSD: &cost}}
	res, err := f.service(d).Sweep(sweepCtx(), sweepItems(), []float64{0.6})
	require.NoError(t, err)
	require.InDelta(t, 100, res.LatencyMs.P95, 1e-9)
	require.Equal(t, 3, f.ledger.rows(string(llmmodel.RoleDecision)))
	require.InDelta(t, 0.003, f.ledger.total(), 1e-12)
	require.Equal(t, 3, f.gate.checks, "the daily gate is read before every Jev call")
}

func TestSweep_StopsAtTheDailyCapWithoutAPartialTable(t *testing.T) {
	f := newSweepFixture()
	f.gate.capUSD = 0
	d := &fakeDecider{routes: threeRoutes()}
	res, err := f.service(d).Sweep(sweepCtx(), sweepItems(), []float64{0.6})
	require.ErrorIs(t, err, errors.ErrBudgetDailyExceeded)
	require.Empty(t, res.Route)
	require.Zero(t, d.calls)
}

func TestSweep_RefusesBadThresholds(t *testing.T) {
	for _, bad := range [][]float64{nil, {-0.1}, {1.1}, {math.NaN()}, {math.Inf(1)}} {
		_, err := newSweep(&fakeDecider{routes: threeRoutes()}).Sweep(sweepCtx(), sweepItems(), bad)
		require.ErrorIs(t, err, errors.ErrEvalUsage)
	}
}

func TestCitationAgreement_CountsAgreementAndFalseFlagsPerGridPoint(t *testing.T) {
	f := newSweepFixture()
	f.judge.byText = map[string]float64{"ok-1": 1, "bad-1": 0, "ok-2": 1}
	pairs := []model.Pair{{Claim: "ok-1", Evidence: "e"}, {Claim: "bad-1", Evidence: "e"}, {Claim: "ok-2", Evidence: "e"}}
	// Jev: pair 0 supported at 0.9, pair 1 (judged unsupported) at 0.2, pair 2 (judged supported) only 0.45 sure
	d := &fakeDecider{citations: []float64{0.9, 0.2, 0.45}}
	res, err := f.service(d).CitationAgreement(sweepCtx(), pairs)
	require.NoError(t, err)
	require.Equal(t, 3, res.Pairs)
	require.Equal(t, 2, res.Supported)
	require.Len(t, res.Points, len(model.CitationFlagGrid()))
	at := func(below float64) model.CitationPoint {
		for _, p := range res.Points {
			if p.FlagBelow == below {
				return p
			}
		}
		return model.CitationPoint{}
	}
	require.InDelta(t, 1.0, at(0.4).Agreement, 1e-9) // flags only pair 1
	require.Zero(t, at(0.4).FalseFlagRate)
	require.InDelta(t, 2.0/3.0, at(0.5).Agreement, 1e-9) // also flags pair 2: a false flag
	require.InDelta(t, 0.5, at(0.5).FalseFlagRate, 1e-9)
	require.Equal(t, 2, at(0.5).Flagged)
	require.Zero(t, at(0.3).MissedFlagRate) // 0.2 is under 0.3, so the bad pair is flagged
	require.Equal(t, 2, d.checks, "pairs go to Jev in batches of BatchSize")
	require.Equal(t, 3, f.judge.calls)
	require.Equal(t, 2, f.ledger.rows(string(llmmodel.RoleDecision)))
}

func TestCitationAgreement_NoPairsIsAnError(t *testing.T) {
	_, err := newSweep(&fakeDecider{}).CitationAgreement(sweepCtx(), nil)
	require.ErrorIs(t, err, errors.ErrEvalUsage)
}
