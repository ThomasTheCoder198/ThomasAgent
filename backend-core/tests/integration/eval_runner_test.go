package integration

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	evalclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/client"
	evalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	evalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/repository"
	evalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	inspectorcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	inspectorservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	evalChatSearchCost = 0.001
	evalChatAnswerCost = 0.002
	evalJudgeCost      = 0.0005
	evalRepeats        = 2
	evalJudgeCalls     = 2 * 4 * evalRepeats // 2 items x 4 metrics x 2 repeats
	evalAnswer         = "Hoàn tiền trong 7 ngày [1]."
	evalOtherOrg       = "other-org"
)

// evalFixture is the real chat path (route, worker, run loop, ledger, budget) with a scripted chat provider and a
// second scripted provider for the judge, driven by the real HTTP ChatClient. Only the session middleware is the
// fixture's header stub, so the client needs no login.
type evalFixture struct {
	*chatHTTPFixture
	judgeLLM *genkitxtest.OpenAIServer
	runner   evalservice.RunnerService
	usage    usagerepository.UsageRepo
	judgeID  uuid.UUID
}

type fixedModels struct {
	byID  map[uuid.UUID]llmmodel.ResolvedModel
	roles map[llmmodel.Role]llmmodel.ResolvedModel
}

func (m fixedModels) Resolve(_ context.Context, role llmmodel.Role) (llmmodel.ResolvedModel, error) {
	if resolved, ok := m.roles[role]; ok {
		return resolved, nil
	}
	return llmmodel.ResolvedModel{}, errors.ErrLLMRoleNotAssigned
}

func (m fixedModels) ResolveModel(_ context.Context, id uuid.UUID) (llmmodel.ResolvedModel, error) {
	if resolved, ok := m.byID[id]; ok {
		return resolved, nil
	}
	return llmmodel.ResolvedModel{}, errors.ErrLLMModelNotFound
}

func newEvalFixture(t *testing.T) *evalFixture {
	t.Helper()
	usageRepo := usagerepository.NewUsageRepo()
	var ledger usageservice.LedgerService
	f := &evalFixture{usage: usageRepo, judgeLLM: genkitxtest.NewOpenAIServer(t), judgeID: uuid.New()}
	f.chatHTTPFixture = newChatHTTPFixture(t, chatHTTPOptions{runDeps: func(wf *workerFixture, deps *chatservice.RunDeps) {
		ledger = usageservice.NewLedgerService(wf.pool, usageRepo, usageservice.NewModelPriceLookup(wf.pool, llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())), time.Now)
		deps.Ledger = ledger
	}})
	f.models.noFast = true
	f.models.chat.ProviderTenantID = tenant.PlatformID // the chat provider is a platform provider: its calls are ledgered
	f.mountInspector(t)
	f.runner = f.newRunner(t, ledger)
	return f
}

func (f *evalFixture) mountInspector(t *testing.T) {
	t.Helper()
	service := inspectorservice.NewInspectorService(f.pool, convrepository.NewRunRepo(), convrepository.NewConversationRepo(), f.usage, nil, "")
	f.router.GET(inspectorcontroller.RoutePath, inspectorcontroller.NewInspectorController(service).HandleInspectRun)
}

func (f *evalFixture) newRunner(t *testing.T, ledger usageservice.LedgerService) evalservice.RunnerService {
	t.Helper()
	// the judge model has a price row, so the estimate is a real number (an unpriced judge is a refusal)
	judgeProvider := seedPricedModel(t, f.pool, "test/judge", costPtr(1), costPtr(4))
	judge := llmmodel.ResolvedModel{ProviderID: judgeProvider, ProviderKind: llmmodel.KindOpenRouter, BaseURL: f.judgeLLM.URL + "/api/v1", APIKey: "sk-judge",
		KeyVersion: "v1", ModelRef: "test/judge", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}, ProviderTenantID: tenant.PlatformID}
	models := fixedModels{
		byID:  map[uuid.UUID]llmmodel.ResolvedModel{f.judgeID: judge},
		roles: map[llmmodel.Role]llmmodel.ResolvedModel{llmmodel.RoleChatDefault: f.models.chat},
	}
	cfg := config.EvalConfig{JudgeModelID: f.judgeID.String(), MaxRunUSD: 100, MaxSetupUSD: 100, JudgeInputTokens: 1500, JudgeOutputTokens: 60}
	judgeService := evalservice.NewJudgeService(models, ledger, cfg,
		evalservice.WithGenerator(evalclient.NewGenkitGenerator(genkitx.NewModelRegistry(genkitx.Config{CacheSize: 4}))))
	budget := budgetservice.NewBudgetService(f.pool, budgetrepository.NewBudgetRepo(), f.usage, config.BudgetConfig{DailyUSD: 100, RunUSD: 50, MaxUSD: 1000}, time.Now)
	return evalservice.NewRunnerService(evalservice.RunnerDeps{
		Driver: evalclient.NewChatClient(f.server.URL, &http.Client{}), Judge: judgeService, JudgeCheck: judgeService,
		Pricer:     usageservice.NewModelPriceLookup(f.pool, llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())),
		Gate:       evalservice.NewBudgetGate(budget),
		Usage:      f.usage,
		JudgeSpend: evalrepository.NewJudgeSpendRepo(),
		DB:         f.pool, Cfg: cfg, Now: time.Now,
	})
}

// scriptChat queues what one chat run consumes: a kb_search call, then the answer.
func (f *evalFixture) scriptChat(runs int) {
	f.scriptChatCosting(runs, evalChatSearchCost, evalChatAnswerCost)
}

func (f *evalFixture) scriptChatCosting(runs int, search, answer float64) {
	for range runs {
		call := searchTurn()
		call.InputTokens, call.OutputTokens, call.Cost = 50, 5, &search
		f.llm.Push(call, genkitxtest.Turn{Text: evalAnswer, InputTokens: 120, OutputTokens: 12, Cost: &answer})
	}
}

func (f *evalFixture) scriptJudge(calls int) {
	for range calls {
		cost := evalJudgeCost
		f.judgeLLM.Push(genkitxtest.Turn{Text: `{"score":0.5}`, InputTokens: 1400, OutputTokens: 12, Cost: &cost})
	}
}

func evalItems() []evalmodel.Item {
	quote := []evalmodel.Expected{{File: "policy.pdf", Quote: "hoàn tiền trong 7 ngày"}}
	return []evalmodel.Item{
		{ID: "g-a2", Lang: "vi", Category: evalmodel.CategoryDocumentQA, Format: "pdf", Question: "Chính sách hoàn tiền là gì?", ExpectedAnswer: "7 ngày", Expected: quote},
		{ID: "g-a3", Lang: "vi", Category: evalmodel.CategoryFollowUp, Question: "Còn trường hợp khác thì sao?", ExpectedAnswer: "7 ngày", Expected: quote,
			History: []evalmodel.HistoryTurn{{Role: evalmodel.RoleUser, Text: "Cho tôi hỏi về hoàn tiền"}, {Role: evalmodel.RoleAssistant, Text: "Vâng."}}},
	}
}

func (f *evalFixture) sumLedger(t *testing.T, query string, args ...any) (float64, int) {
	t.Helper()
	var sum float64
	var rows int
	require.NoError(t, f.pool.QueryRow(context.Background(), query, args...).Scan(&sum, &rows))
	return sum, rows
}

func TestEvalRunner_ScoresAnA2AndAnA3ItemEndToEndAndTheCostsAddUp(t *testing.T) {
	f := newEvalFixture(t)
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	f.scriptChat(3) // A2 run, A3 warm-up run, A3 scored run
	f.scriptJudge(evalJudgeCalls)
	ctx := tenant.WithID(context.Background(), testOrgID)

	rep, err := f.runner.Run(ctx, evalmodel.RunInput{Items: evalItems(), Repeats: evalRepeats, Label: "m6-test", SetSha256: "abc", OrgID: testOrgID, AgentID: f.agent.String()})

	require.NoError(t, err)
	require.False(t, rep.Incomplete)
	require.Equal(t, 2, rep.Counts.Scored)
	require.Equal(t, 1.0, *rep.Metrics[evalmodel.MetricRecall5].Value, "the quote is in the block ragx returned for both items")
	scoredRuns := scoredRunIDs(t, rep)
	require.Len(t, scoredRuns, 2)

	// perRunUsd is the sum of the scored runs' llm_usage rows over the scored count; the warm-up run is not in it.
	scoredSum, _ := f.sumLedger(t, `SELECT COALESCE(sum(cost_usd),0)::float8, count(*) FROM llm_usage WHERE run_id = ANY($1)`, scoredRuns)
	require.InDelta(t, 2*(evalChatSearchCost+evalChatAnswerCost), scoredSum, 1e-9)
	require.InDelta(t, scoredSum/2, rep.Cost.PerRunUSD, 1e-9)
	require.InDelta(t, evalChatSearchCost+evalChatAnswerCost, rep.Cost.WarmupCostUSD, 1e-9)
	require.Zero(t, rep.Cost.UnpricedCalls)

	// judge rows: role eval_judge, no run, the eval org's tenant; the report reads them back.
	judgeSum, judgeRows := f.sumLedger(t, `SELECT COALESCE(sum(cost_usd),0)::float8, count(*) FROM llm_usage WHERE role = 'eval_judge' AND run_id IS NULL AND tenant_id = $1`, testOrgID)
	require.Equal(t, evalJudgeCalls, judgeRows)
	require.InDelta(t, evalJudgeCalls*evalJudgeCost, judgeSum, 1e-9)
	require.InDelta(t, judgeSum, rep.Cost.JudgeCostUSD, 1e-9)

	// the platform daily cap counts the judge rows with the chat rows
	day := time.Now().UTC().Truncate(24 * time.Hour)
	across, _, err := f.usage.SumCostAcrossTenants(context.Background(), f.pool, day.Add(-time.Hour), day.Add(48*time.Hour))
	require.NoError(t, err)
	allRows, _ := f.sumLedger(t, `SELECT COALESCE(sum(cost_usd),0)::float8, count(*) FROM llm_usage`)
	require.InDelta(t, allRows, across, 1e-9)
	require.GreaterOrEqual(t, across, judgeSum+scoredSum)
}

func TestEvalRunner_TheEvalOrgsRunsAreInvisibleFromAnotherOrg(t *testing.T) {
	f := newEvalFixture(t)
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	f.scriptChat(1)
	f.scriptJudge(4 * evalRepeats)
	ctx := tenant.WithID(context.Background(), testOrgID)
	rep, err := f.runner.Run(ctx, evalmodel.RunInput{Items: evalItems()[:1], Repeats: evalRepeats, OrgID: testOrgID, AgentID: f.agent.String()})
	require.NoError(t, err)
	runID := scoredRunIDs(t, rep)[0]

	own := f.inspect(t, runID, testOrgID)
	defer own.Body.Close()
	require.Equal(t, http.StatusOK, own.StatusCode)
	other := f.inspect(t, runID, evalOtherOrg)
	defer other.Body.Close()
	require.Equal(t, http.StatusNotFound, other.StatusCode, "another org's session never reads the eval org's run")
}

func TestEvalRunner_ADailyCapReachedByTheChatTurnRefusesTheJudgeCallsAndSaysIncomplete(t *testing.T) {
	f := newEvalFixture(t)
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	f.scriptChatCosting(1, 0.03, 0.03) // one 0.06 USD run, far above what the estimate (no baseline run cost given) allowed for
	f.scriptJudge(4 * evalRepeats)
	// 0.02 USD of the 100 USD cap is left: the estimate (judge only, 0.0139) fits, the chat turn starts under the cap and
	// finishes over it, and every judge call that would follow is refused before it is made
	_, err := f.pool.Exec(context.Background(), `INSERT INTO llm_usage (call_key, tenant_id, provider, model_ref, role, cost_usd, cost_source, outcome)
		VALUES ('seed', $1, 'p', 'm', 'chat.default', 99.98, 'provider', 'success')`, testOrgID)
	require.NoError(t, err)
	ctx := tenant.WithID(context.Background(), testOrgID)

	rep, err := f.runner.Run(ctx, evalmodel.RunInput{Items: evalItems()[:1], Repeats: evalRepeats, OrgID: testOrgID, AgentID: f.agent.String()})

	require.NoError(t, err)
	require.True(t, rep.Incomplete)
	require.Equal(t, []string{"g-a2"}, rep.SkippedIDs)
	require.Zero(t, rep.Counts.Scored)
	_, judgeRows := f.sumLedger(t, `SELECT COALESCE(sum(cost_usd),0)::float8, count(*) FROM llm_usage WHERE role = 'eval_judge'`)
	require.Zero(t, judgeRows, "no judge call was made over the cap")
	require.Empty(t, f.judgeLLM.Requests())
}

func (f *evalFixture) inspect(t *testing.T, runID, org string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, fmt.Sprintf("%s"+inspectorPathFormat, f.server.URL, testOrgID, runID), nil)
	require.NoError(t, err)
	req.Header.Set(headerTestOrg, org)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return res
}

func scoredRunIDs(t *testing.T, rep evalmodel.Report) []string {
	t.Helper()
	var ids []string
	for _, item := range rep.Items {
		if item.Outcome["status"] == evalmodel.OutcomeScored {
			ids = append(ids, item.Outcome["runId"].(string))
		}
	}
	return ids
}
