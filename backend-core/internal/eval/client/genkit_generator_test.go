package client_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

func TestGenkitGenerator_SendsSystemAndPromptAndReturnsTextUsageAndCost(t *testing.T) {
	cost := 0.0009
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: `{"score":0.8}`, InputTokens: 1400, OutputTokens: 12, Cost: &cost})
	resolved := llmmodel.ResolvedModel{ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1",
		APIKey: "sk-judge", KeyVersion: "v1", ModelRef: "judge/model", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}}
	gen := client.NewGenkitGenerator(genkitx.NewModelRegistry(genkitx.Config{CacheSize: 4}))

	result, err := gen.Generate(context.Background(), resolved, service.GenerateRequest{System: "rules", Prompt: "<data>x</data>", MaxOutputTokens: 60})

	require.NoError(t, err)
	require.Equal(t, `{"score":0.8}`, result.Text)
	require.Equal(t, int64(1400), result.Usage.InputTokens)
	require.NotNil(t, result.Usage.CostUSD)
	require.InDelta(t, cost, *result.Usage.CostUSD, 1e-9)
	require.GreaterOrEqual(t, result.Attempts, 1)
	requests := server.Requests()
	require.Len(t, requests, 1)
	require.EqualValues(t, 60, requests[0].Body["max_tokens"], "the configured judge output tokens cap the reply")
	messages := requests[0].Body["messages"].([]any)
	require.Equal(t, "system", messages[0].(map[string]any)["role"])
}
