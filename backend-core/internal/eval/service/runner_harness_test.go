package service

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	warmupText   = "warm-turn"
	mainQuestion = "main-question"
	policyAnswer = "Khách được hoàn tiền trong 7 ngày [1]."
	policyBlock  = "Khách được hoàn tiền trong 7 ngày."
)

// fakeDriver stands in for the chat HTTP API: every Ask puts one priced chat row on the ledger under a fresh run id.
type fakeDriver struct {
	mu        sync.Mutex
	ledger    *fakeLedger
	chatCost  float64
	costByRun map[string]float64 // "main" for the scored question, "warm" for a replayed history turn
	turns     map[string]model.Turn
	fail      map[string]error
	calls     int
	asked     []string
	usage     *genkitx.Usage // overrides the priced row (an unpriced or cached one)
	// delay holds a call before it takes the lock, so concurrent calls finish out of order.
	delay func(text string) time.Duration
	// failFirst makes the first N asks of a text fail with fail[text]; the failed run still costs failedCost (6.1-9).
	failFirst  map[string]int
	failedCost float64
	// toolErrors makes a text's turn complete with those tool-output-error codes, or only its first toolErrorsFirst[text]
	// turns (R-8q: a kb_search that failed inside a turn that still finished).
	toolErrors      map[string][]errors.Code
	toolErrorsFirst map[string]int
}

func (d *fakeDriver) Ask(_ context.Context, _, _ string, _ uuid.UUID, text string) (model.Turn, error) {
	if d.delay != nil {
		time.Sleep(d.delay(text))
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	d.asked = append(d.asked, text)
	if err := d.nextFailure(text); err != nil {
		failed := uuid.New()
		if d.ledger != nil && d.failedCost > 0 {
			d.ledger.add("chat.default", &failed, d.failedCost)
		}
		return model.Turn{RunID: failed}, err
	}
	runID := uuid.New()
	if d.ledger != nil {
		d.record(text, runID)
	}
	turn, ok := d.turns[text]
	if !ok {
		turn = policyTurn()
	}
	turn.RunID = runID
	turn.ToolErrorCodes = d.nextToolErrors(text)
	return turn, nil
}

func (d *fakeDriver) nextToolErrors(text string) []errors.Code {
	codes := d.toolErrors[text]
	left, limited := d.toolErrorsFirst[text]
	switch {
	case !limited:
		return codes
	case left > 0:
		d.toolErrorsFirst[text]--
		return codes
	}
	return nil
}

// nextFailure is the error this ask fails with: always fail[text], or only its first failFirst[text] times.
func (d *fakeDriver) nextFailure(text string) error {
	err := d.fail[text]
	left, limited := d.failFirst[text]
	switch {
	case err == nil:
		return nil
	case !limited:
		return err
	case left > 0:
		d.failFirst[text]--
		return err
	}
	return nil
}

func (d *fakeDriver) record(text string, runID uuid.UUID) {
	cost := d.chatCost
	if len(d.costByRun) > 0 {
		cost = d.costByRun["main"]
		if text == warmupText {
			cost = d.costByRun["warm"]
		}
	}
	if d.usage != nil {
		d.ledger.addUsage("chat.default", &runID, *d.usage)
		return
	}
	d.ledger.add("chat.default", &runID, cost)
}

func policyTurn() model.Turn {
	return model.Turn{Answer: policyAnswer, Route: "kb", Confidence: 0.9, DurationMs: 100, FinishReason: "stop",
		Sources: []model.Source{{ID: "S1", FileName: "policy.pdf", PageStart: 3, PageEnd: 3, BlockTexts: []string{policyBlock}}}}
}

// ledgeredJudge is a Judge that behaves like the real one toward the ledger: one eval_judge row, no run, per call.
type ledgeredJudge struct {
	mu     sync.Mutex
	ledger *fakeLedger
	cost   float64
	score  func(metric string, repeat int) float64
	calls  int
}

func newLedgeredJudge(l *fakeLedger, cost float64) *ledgeredJudge {
	return &ledgeredJudge{ledger: l, cost: cost, score: func(string, int) float64 { return 0.8 }}
}

func (j *ledgeredJudge) call(ctx context.Context, metric string) (float64, genkitx.Usage, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.calls++
	scope := scopeOf(ctx)
	cost := j.cost
	usage := genkitx.Usage{InputTokens: 1500, OutputTokens: 60, CostUSD: &cost}
	_, _, err := j.ledger.Record(ctx, usageservice.LedgerCall{
		CallKey: fmt.Sprintf(judgeKeyFormat, scope.EvalRunID, scope.ItemID, metric, scope.Repeat),
		Role:    string(llmmodel.RoleEvalJudge), Usage: usage, KeyOwnerTenantID: tenant.PlatformID,
	})
	return j.score(metric, scope.Repeat), usage, err
}

func (j *ledgeredJudge) Faithfulness(ctx context.Context, _ string, _ []string) (float64, genkitx.Usage, error) {
	return j.call(ctx, model.MetricFaithfulness)
}

func (j *ledgeredJudge) CitationPrecision(ctx context.Context, _ []model.Pair) (float64, genkitx.Usage, error) {
	return j.call(ctx, model.MetricCitationPrec)
}

func (j *ledgeredJudge) AnswerRelevance(ctx context.Context, _, _ string) (float64, genkitx.Usage, error) {
	return j.call(ctx, model.MetricAnswerRelevance)
}

func (j *ledgeredJudge) AnswerCorrectness(ctx context.Context, _, _ string) (float64, genkitx.Usage, error) {
	return j.call(ctx, model.MetricAnswerCorrect)
}

// fakeJudge scores everything 1 and writes nothing; it only has to exist for estimate tests.
type fakeJudge struct{}

func (fakeJudge) Faithfulness(context.Context, string, []string) (float64, genkitx.Usage, error) {
	return 1, genkitx.Usage{}, nil
}

func (fakeJudge) CitationPrecision(context.Context, []model.Pair) (float64, genkitx.Usage, error) {
	return 1, genkitx.Usage{}, nil
}

func (fakeJudge) AnswerRelevance(context.Context, string, string) (float64, genkitx.Usage, error) {
	return 1, genkitx.Usage{}, nil
}

func (fakeJudge) AnswerCorrectness(context.Context, string, string) (float64, genkitx.Usage, error) {
	return 1, genkitx.Usage{}, nil
}

// fakeChecker is the JudgeChecker and Pricer of a harness whose judge is independent; priced=false is an unpriced model.
type fakeChecker struct {
	model  model.JudgeModel
	price  Price
	priced bool
}

func (c fakeChecker) Check(context.Context) (model.JudgeModel, error) { return c.model, nil }

func (c fakeChecker) PriceFor(context.Context, uuid.UUID, string) (float64, float64, bool, error) {
	return c.price.InputUSDPerToken * tokensPerMTok, c.price.OutputUSDPerToken * tokensPerMTok, c.priced, nil
}

// fixedGate answers a fixed headroom and never refuses.
type fixedGate struct{ remaining float64 }

func (g fixedGate) CheckDaily(context.Context) error { return nil }

func (g fixedGate) Status(context.Context) (model.BudgetHeadroom, error) {
	return model.BudgetHeadroom{EffectiveDailyUSD: g.remaining}, nil
}

type harness struct {
	deps RunnerDeps
}

type runnerOption func(*harness)

func withGate(g BudgetGate) runnerOption { return func(h *harness) { h.deps.Gate = g } }
func withMetrics(metrics ...string) runnerOption {
	return func(h *harness) { h.deps.JudgeMetrics = metrics }
}
func withPrice(p Price) runnerOption {
	return func(h *harness) {
		c := h.deps.Pricer.(fakeChecker)
		c.price = p
		h.deps.Pricer = c
	}
}
func withUnpricedJudgeModel() runnerOption {
	return func(h *harness) {
		c := h.deps.Pricer.(fakeChecker)
		c.priced = false
		h.deps.Pricer = c
	}
}
func withHeadroom(usd float64) runnerOption {
	return func(h *harness) { h.deps.Gate = fixedGate{remaining: usd} }
}
func withMaxRun(usd float64) runnerOption { return func(h *harness) { h.deps.Cfg.MaxRunUSD = usd } }
func withEvalConfig(mutate func(*config.EvalConfig)) runnerOption {
	return func(h *harness) { mutate(&h.deps.Cfg) }
}

// newRunner wires the runner over fakes. The default price and token counts are zero and the caps are huge, so an
// estimate never refuses unless a test asks it to.
func newRunner(t *testing.T, driver ChatDriver, judge Judge, ledger *fakeLedger, opts ...runnerOption) RunnerService {
	t.Helper()
	if fake, ok := driver.(*fakeDriver); ok && fake.ledger == nil {
		fake.ledger = ledger
	}
	checker := fakeChecker{model: model.JudgeModel{ProviderID: uuid.New(), ModelRef: "judge/model"}, priced: true}
	h := &harness{deps: RunnerDeps{
		Driver: driver, Judge: judge, JudgeCheck: checker, Pricer: checker, Gate: newFakeGate(ledger, 1e9), Usage: ledger, JudgeSpend: ledger,
		Cfg: config.EvalConfig{MaxRunUSD: 1e9}, Now: func() time.Time { return time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC) },
	}}
	for _, opt := range opts {
		opt(h)
	}
	return NewRunnerService(h.deps)
}

// newRunnerWith builds a runner whose judge check is the real JudgeService over fakes, for the independence cases.
func newRunnerWith(t *testing.T, cfg config.EvalConfig, env judgeEnv) RunnerService {
	t.Helper()
	ledger := newFakeLedger()
	judge := NewJudgeService(env.resolver, ledger, cfg)
	driver := &fakeDriver{ledger: ledger}
	return NewRunnerService(RunnerDeps{Driver: driver, Judge: judge, JudgeCheck: judge, Pricer: fakeChecker{priced: true}, Gate: newFakeGate(ledger, 1e9),
		Usage: ledger, JudgeSpend: ledger, Cfg: config.EvalConfig{MaxRunUSD: 1e9}, Now: time.Now})
}

func a2Item(id string) model.Item {
	return model.Item{ID: id, Lang: "vi", Category: model.CategoryDocumentQA, Format: "pdf", Subtype: "clause", Question: id + " " + mainQuestion,
		Expected: []model.Expected{{File: "policy.pdf", Quote: "hoàn tiền trong 7 ngày"}}}
}

func threeItems() []model.Item { return []model.Item{a2Item("g-1"), a2Item("g-2"), a2Item("g-3")} }

func followUpItemWithOneWarmupTurn() model.Item {
	return model.Item{ID: "g-f", Lang: "vi", Category: model.CategoryFollowUp, Question: mainQuestion, ExpectedAnswer: "7 ngày",
		History:  []model.HistoryTurn{{Role: model.RoleUser, Text: warmupText}, {Role: model.RoleAssistant, Text: "đã trả lời"}},
		Expected: []model.Expected{{File: "policy.pdf", Quote: "hoàn tiền trong 7 ngày"}}}
}

// inFlightDriver counts the Asks running at once.
type inFlightDriver struct {
	*fakeDriver
	gaugeMu sync.Mutex
	now     int
	high    int
}

func (d *inFlightDriver) Ask(ctx context.Context, org, agent string, conversation uuid.UUID, text string) (model.Turn, error) {
	d.gaugeMu.Lock()
	d.now++
	d.high = max(d.high, d.now)
	d.gaugeMu.Unlock()
	time.Sleep(inFlightHold)
	defer func() {
		d.gaugeMu.Lock()
		d.now--
		d.gaugeMu.Unlock()
	}()
	return d.fakeDriver.Ask(ctx, org, agent, conversation, text)
}

func (d *inFlightDriver) peak() int {
	d.gaugeMu.Lock()
	defer d.gaugeMu.Unlock()
	return d.high
}

const inFlightHold = 5 * time.Millisecond
