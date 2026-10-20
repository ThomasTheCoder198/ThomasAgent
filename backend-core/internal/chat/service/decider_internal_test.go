package service

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

var citationPairs = []CitationPair{
	{SourceID: "S1", Claim: "Hoàn tiền trong 30 ngày.", Evidence: "Khách được hoàn tiền trong vòng 30 ngày."},
	{SourceID: "S2", Claim: "Hoàn tiền trong 90 ngày.", Evidence: "Khách được hoàn tiền trong vòng 30 ngày."},
}

func noulAnswer(probability float64) map[string]any {
	return map[string]any{"type": "noul", "noul": probability}
}

func TestPickDecider_SystemOneForAnOpenRouterDecisionModel(t *testing.T) {
	server := genkitxtest.NewDecisionsServer(t, map[string]any{"pair_0": noulAnswer(0.93), "pair_1": noulAnswer(0.08)})
	resolved := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "sk-decision",
		KeyVersion: "v1", ModelRef: "typesafe/jev-1.14", Capabilities: []llmmodel.Capability{llmmodel.CapabilityDecision},
	}

	decider, err := pickDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)

	require.NoError(t, err)
	require.IsType(t, systemoneDecider{}, decider)
	probabilities, err := decider.CheckCitations(context.Background(), citationPairs)
	require.NoError(t, err)
	require.Equal(t, []float64{0.93, 0.08}, probabilities, "one probability per pair, in order")
	body := server.Requests()[0].Body
	require.Contains(t, body["questions"], "pair_0")
	require.Contains(t, body["questions"], "pair_1")
}

func TestPickDecider_ChatDeciderForAnyOtherModel(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: `{"verdicts":[{"index":1,"supported":false}]}`})
	resolved := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "sk-test",
		KeyVersion: "v1", ModelRef: "test/fast", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat},
	}

	decider, err := pickDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)

	require.NoError(t, err)
	require.IsType(t, chatDecider{}, decider)
	decision, err := decider.Route(context.Background(), RouteInput{Question: "xin chào"})
	require.NoError(t, err)
	require.Equal(t, RouteDecision{Route: RouteKB}, decision, "uncalibrated and never a fast route")
	require.Empty(t, server.Requests(), "the fallback's Route makes no model call")
	probabilities, err := decider.CheckCitations(context.Background(), citationPairs)
	require.NoError(t, err)
	require.Equal(t, []float64{supportedProbability, unsupportedProbability}, probabilities, "a missing verdict never flags")
}

func TestPickDecider_RejectsAKindWithNoAdapter(t *testing.T) {
	resolved := llmmodel.ResolvedModel{ProviderKind: llmmodel.KindAnthropic, ModelRef: "x", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}}

	_, err := pickDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)

	require.Error(t, err)
}
