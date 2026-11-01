package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	ledgerModelCost = 0.0123
	ledgerTitleCost = 0.0004
)

// revokeBeforeFinish loses the run's lease an instant before FinishRun, the way a stalled heartbeat does: the fenced
// write then refuses and the run never commits.
type revokeBeforeFinish struct {
	convservice.ChatStore
	pool *pgxpool.Pool
}

func (s *revokeBeforeFinish) FinishRun(ctx context.Context, lease convmodel.Lease, run convmodel.Run, assistant convmodel.Message, closed ...approvalmodel.Approval) error {
	if _, err := s.pool.Exec(context.Background(), `UPDATE runs SET lease_until = now() - interval '1 second' WHERE id = $1`, lease.RunID); err != nil {
		return err
	}
	return s.ChatStore.FinishRun(ctx, lease, run, assistant, closed...)
}

func ledgerRunService(t *testing.T, f *workerFixture, provider *genkitxtest.OpenAIServer, adjust ...func(*chatservice.RunDeps)) chatservice.RunService {
	t.Helper()
	model := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: provider.URL + "/api/v1", APIKey: "sk-test", KeyVersion: "v1",
		ModelRef: "test/chat", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools},
		ProviderTenantID: tenant.PlatformID,
	}
	ledger := usageservice.NewLedgerService(f.pool, usagerepository.NewUsageRepo(),
		usageservice.NewModelPriceLookup(f.pool, llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())), time.Now)
	withLedger := func(deps *chatservice.RunDeps) { deps.Ledger = ledger }
	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	return newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, newFakeRagx(t).caller(t, f.logs), callLog,
		append([]func(*chatservice.RunDeps){withLedger}, adjust...)...)
}

// beginAndDeliver starts a run and has the worker handler execute it.
func beginAndDeliver(t *testing.T, f *workerFixture, text string) convmodel.Run {
	t.Helper()
	ctx, _ := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-1", text, "a-1"))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))
	return started
}

type ledgerRow struct {
	role, source, outcome string
	cost                  *float64
	step                  int
}

func ledgerRows(t *testing.T, f *workerFixture, runID uuid.UUID) []ledgerRow {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT role, cost_source, outcome, cost_usd::float8, step FROM llm_usage WHERE run_id = $1
		ORDER BY step, call_key`, runID)
	require.NoError(t, err)
	defer rows.Close()
	var out []ledgerRow
	for rows.Next() {
		var row ledgerRow
		require.NoError(t, rows.Scan(&row.role, &row.source, &row.outcome, &row.cost, &row.step))
		out = append(out, row)
	}
	require.NoError(t, rows.Err())
	return out
}

// Index Review Focus 3: the money of a call already made is on the ledger even when the lease is lost before
// FinishRun, and the run row, which never committed, has no cost.
func TestRun_LedgerRowSurvivesLeaseLoss(t *testing.T) {
	f := newWorkerFixture(t, nil)
	cost := ledgerModelCost
	provider := genkitxtest.NewOpenAIServer(t,
		genkitxtest.Turn{Text: "Xin chào.", InputTokens: 50, OutputTokens: 5, Cost: &cost},
		genkitxtest.Turn{Text: "Chào", InputTokens: 5, OutputTokens: 1},
	)
	run := ledgerRunService(t, f, provider, func(deps *chatservice.RunDeps) {
		deps.Store = &revokeBeforeFinish{ChatStore: f.store, pool: f.pool}
	})
	f.handler.Executor = run

	started := beginAndDeliver(t, f, "chào")

	rows := ledgerRows(t, f, started.ID)
	require.NotEmpty(t, rows, "the ledger kept the call")
	require.Equal(t, "chat.default", rows[0].role)
	require.Equal(t, "provider", rows[0].source)
	require.Equal(t, "success", rows[0].outcome)
	require.NotNil(t, rows[0].cost)
	require.InDelta(t, ledgerModelCost, *rows[0].cost, 1e-9)
	var status string
	var runCost *float64
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status, cost_usd::float8 FROM runs WHERE id = $1`, started.ID).Scan(&status, &runCost))
	require.Equal(t, "running", status, "the lease was lost: FinishRun never committed")
	require.Nil(t, runCost, "runs.cost_usd is written only by the fenced FinishRun")
}

// R3: a finished run's cost is the sum of its ledger rows, and reading the run back returns it.
func TestRun_FinishRunStoresTheLedgerCost(t *testing.T) {
	f := newWorkerFixture(t, nil)
	modelCost, titleCost := ledgerModelCost, ledgerTitleCost
	provider := genkitxtest.NewOpenAIServer(t,
		genkitxtest.Turn{Text: "Xin chào.", InputTokens: 50, OutputTokens: 5, Cost: &modelCost},
		genkitxtest.Turn{Text: "Chào", InputTokens: 5, OutputTokens: 1, Cost: &titleCost},
	)
	f.handler.Executor = ledgerRunService(t, f, provider)

	started := beginAndDeliver(t, f, "chào")

	var ledgerSum float64
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT sum(cost_usd)::float8 FROM llm_usage WHERE run_id = $1`, started.ID).Scan(&ledgerSum))
	require.InDelta(t, ledgerModelCost+ledgerTitleCost, ledgerSum, 1e-9)
	stored, err := convrepository.NewRunRepo().GetRun(f.ctx, f.pool, started.ID)
	require.NoError(t, err)
	require.Equal(t, convmodel.RunStatusCompleted, stored.Status)
	require.NotNil(t, stored.CostUSD, "GetRun reads runs.cost_usd")
	require.InDelta(t, ledgerSum, *stored.CostUSD, 1e-9, "the run and the ledger agree")
	var steps int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM llm_usage u JOIN run_steps s ON s.run_id = u.run_id AND s.step = u.step
		WHERE u.run_id = $1`, started.ID).Scan(&steps))
	require.Equal(t, 2, steps, "each ledger row joins the run_steps row of its step")
}
