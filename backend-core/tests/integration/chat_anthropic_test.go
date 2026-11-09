package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// TestChatRun_AnAnthropicCompatibleProviderAnswersARunWithAToolCall runs the real run loop against a fake
// Anthropic-compatible gateway (custom base URL prefix): a kb_search tool call, a cited answer, usage totals, the
// key only in x-api-key and never in logs, no request id sent to the provider.
func TestChatRun_AnAnthropicCompatibleProviderAnswersARunWithAToolCall(t *testing.T) {
	f := newWorkerFixture(t, nil)
	provider := genkitxtest.NewAnthropicServer(t,
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "toolu_1", Name: "kb_search", Arguments: `{"query":"hoàn tiền"}`}}, InputTokens: 50, OutputTokens: 5},
		genkitxtest.Turn{Text: "Được hoàn tiền trong 7 ngày [1].", InputTokens: 120, OutputTokens: 12},
	)
	ragxServer := newFakeRagx(t)
	ragxServer.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	model := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindAnthropic, BaseURL: provider.URL + "/anthropic", APIKey: "sk-ant-test", KeyVersion: "v1",
		ModelRef: "claude-test", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools},
		ProviderTenantID: tenant.PlatformID,
	}
	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	f.handler.Executor = newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, ragxServer.caller(t, f.logs), callLog)

	ctx, _ := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-1", "Chính sách hoàn tiền?", "a-1"))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))

	var status, modelRef string
	var inputTokens, outputTokens int64
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status, model_ref, input_tokens, output_tokens FROM runs WHERE id = $1`, started.ID).
		Scan(&status, &modelRef, &inputTokens, &outputTokens))
	require.Equal(t, "completed", status)
	require.Equal(t, "claude-test", modelRef)
	require.EqualValues(t, 170, inputTokens)
	require.EqualValues(t, 17, outputTokens)
	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, "source-document")
	require.Contains(t, parts, "Được hoàn tiền trong 7 ngày [1].")
	require.Len(t, ragxServer.calls(), 1)

	require.GreaterOrEqual(t, len(provider.Requests()), 2)
	for _, request := range provider.Requests() {
		require.Equal(t, "/anthropic/v1/messages", request.Path)
		require.Equal(t, "sk-ant-test", request.Header.Get("X-Api-Key"))
		require.Empty(t, request.Header.Get("X-Request-Id"))
	}
	require.False(t, strings.Contains(f.logs.buf.String(), "sk-ant-test"), "the provider key is never logged")
}
