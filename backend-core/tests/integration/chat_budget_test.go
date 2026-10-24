package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	budgetChatDailyUSD = 5.0
	// budgetChatRunUSD is far above one run's cost, so the daily check is the only cap this test exercises.
	budgetChatRunUSD  = 10.0
	budgetChatRunCost = 3.0
	budgetChatRuns    = 2
)

// platformChatModels resolves the fixture's one model for role chat.default only, as a platform provider's, so the
// ledger prices every call and no housekeeping call (title, citation check) adds spend the test did not script.
type platformChatModels struct{ chatservice.ModelResolver }

func (m platformChatModels) Resolve(ctx context.Context, role llmmodel.Role) (llmmodel.ResolvedModel, error) {
	if role != llmmodel.RoleChatDefault {
		return llmmodel.ResolvedModel{}, errors.ErrLLMRoleNotAssigned
	}
	return m.own(m.ModelResolver.Resolve(ctx, role))
}

func (m platformChatModels) ResolveModel(ctx context.Context, id uuid.UUID) (llmmodel.ResolvedModel, error) {
	return m.own(m.ModelResolver.ResolveModel(ctx, id))
}

func (platformChatModels) own(resolved llmmodel.ResolvedModel, err error) (llmmodel.ResolvedModel, error) {
	resolved.ProviderTenantID = tenant.PlatformID
	return resolved, err
}

// withRealBudget gives the run loop the real ledger and the real budget guard over the fixture's Postgres.
func withRealBudget(f *workerFixture, deps *chatservice.RunDeps) {
	usage := usagerepository.NewUsageRepo()
	deps.Models = platformChatModels{deps.Models}
	deps.Ledger = usageservice.NewLedgerService(f.pool, usage,
		usageservice.NewModelPriceLookup(f.pool, llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())), time.Now)
	deps.Budget = budgetservice.NewBudgetService(f.pool, budgetrepository.NewBudgetRepo(), usage,
		config.BudgetConfig{DailyUSD: budgetChatDailyUSD, RunUSD: budgetChatRunUSD, MaxUSD: budgetMaxUSD}, time.Now)
}

// Index Review Focus 1: the daily check is not a reservation. Two sends that arrive while nothing is spent both start;
// once their spend has landed the next send is refused, as plain JSON, before any run, message or job exists.
func TestBudget_SpendLandingAfterTwoRunsRefusesTheThird(t *testing.T) {
	f := newChatHTTPFixture(t, chatHTTPOptions{runDeps: withRealBudget})
	cost := budgetChatRunCost
	f.llm.Push(
		genkitxtest.Turn{Text: "Xin chào.", InputTokens: 10, OutputTokens: 3, Cost: &cost},
		genkitxtest.Turn{Text: "Chào bạn.", InputTokens: 10, OutputTokens: 3, Cost: &cost},
	)
	// Both runs are held at their provider call until both sends were accepted, so neither has spent anything yet.
	release := make(chan struct{})
	f.llm.OnRequest(func(ctx context.Context, _ genkitxtest.Request) {
		select {
		case <-release:
		case <-ctx.Done():
		}
	})

	var streams []*bufio.Reader
	for _, text := range []string{"câu một", "câu hai"} {
		res := f.chat(context.Background(), t, f.submitBody(uuid.New(), text))
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode, "at spend 0 the send starts")
		require.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
		streams = append(streams, bufio.NewReader(res.Body))
	}
	close(release)
	for _, stream := range streams {
		done, _ := sseUntil(t, stream, doneFrame)
		require.Equal(t, doneFrame, done)
	}
	require.Eventually(t, func() bool {
		return countRows(t, f.pool, `SELECT count(*) FROM runs WHERE status = 'completed'`) == budgetChatRuns
	}, chatEventuallyFor, chatEventuallyGap)
	var spent float64
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT sum(cost_usd)::float8 FROM llm_usage`).Scan(&spent))
	require.InDelta(t, budgetChatRuns*budgetChatRunCost, spent, 1e-9, "both runs landed their spend")
	runsBefore := countRows(t, f.pool, `SELECT count(*) FROM runs`)
	outboxBefore := countRows(t, f.pool, `SELECT count(*) FROM outbox WHERE topic = 'chat.runs'`)
	conversation := uuid.New()

	res := f.chat(context.Background(), t, f.submitBody(conversation, "câu ba"))
	defer res.Body.Close()

	require.Equal(t, http.StatusPaymentRequired, res.StatusCode)
	require.Contains(t, res.Header.Get("Content-Type"), "application/json")
	require.Empty(t, res.Header.Get("x-vercel-ai-ui-message-stream"), "no SSE headers on a refusal")
	require.NotContains(t, res.Header.Get("Content-Type"), "text/event-stream")
	var response struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&response))
	require.Equal(t, string(errors.CodeBudgetDailyExceeded), response.Error.Code)
	require.InDelta(t, budgetChatRuns*budgetChatRunCost, response.Error.Details["spentUsd"], 1e-9)
	require.InDelta(t, budgetChatDailyUSD, response.Error.Details["limitUsd"], 1e-9)
	require.NotEmpty(t, response.Error.Details["resetsAt"])
	require.Equal(t, runsBefore, countRows(t, f.pool, `SELECT count(*) FROM runs`), "no run row for the refused send")
	require.Equal(t, outboxBefore, countRows(t, f.pool, `SELECT count(*) FROM outbox WHERE topic = 'chat.runs'`), "no job for it")
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1`, conversation), "no empty conversation")
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conversation))
}
