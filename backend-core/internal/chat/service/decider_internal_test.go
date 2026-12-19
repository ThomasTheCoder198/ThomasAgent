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
	{SourceIDs: []string{"S1"}, Claim: "Hoàn tiền trong 30 ngày.", Evidence: "Khách được hoàn tiền trong vòng 30 ngày."},
	{SourceIDs: []string{"S2"}, Claim: "Hoàn tiền trong 90 ngày.", Evidence: "Khách được hoàn tiền trong vòng 30 ngày."},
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
	probabilities, _, err := decider.CheckCitations(context.Background(), citationPairs)
	require.NoError(t, err)
	require.Equal(t, []float64{0.93, 0.08}, probabilities, "one probability per pair, in order")
	body := server.Requests()[0].Body
	require.Contains(t, body["questions"], "pair_0")
	require.Contains(t, body["questions"], "pair_1")
}

func TestNewDecider_IsThePickDeciderTheRunUsesForOtherPackages(t *testing.T) {
	server := genkitxtest.NewDecisionsServer(t, map[string]any{"pair_0": noulAnswer(0.5)})
	resolved := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "sk-decision",
		KeyVersion: "v1", ModelRef: "typesafe/jev-1.14", Capabilities: []llmmodel.Capability{llmmodel.CapabilityDecision},
	}

	decider, err := NewDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)

	require.NoError(t, err)
	require.IsType(t, systemoneDecider{}, decider)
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
	decision, _, err := decider.Route(context.Background(), RouteInput{Question: "xin chào"})
	require.NoError(t, err)
	require.Equal(t, RouteDecision{Route: RouteKB}, decision, "uncalibrated and never a fast route")
	require.Empty(t, server.Requests(), "the fallback's Route makes no model call")
	probabilities, _, err := decider.CheckCitations(context.Background(), citationPairs)
	require.NoError(t, err)
	require.Equal(t, []float64{supportedProbability, unsupportedProbability}, probabilities, "a missing verdict never flags")
}

func TestPickDecider_RejectsAKindWithNoAdapter(t *testing.T) {
	resolved := llmmodel.ResolvedModel{ProviderKind: llmmodel.KindAnthropic, ModelRef: "x", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat}}

	_, err := pickDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)

	require.Error(t, err)
}

const reportedCost = 0.0004

func systemOneDeciderOn(t *testing.T, server *genkitxtest.DecisionsServer) Decider {
	t.Helper()
	resolved := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "sk-decision",
		KeyVersion: "v1", ModelRef: "typesafe/jev-1.14", Capabilities: []llmmodel.Capability{llmmodel.CapabilityDecision},
	}
	decider, err := pickDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)
	require.NoError(t, err)
	return decider
}

// R6: the decision API's usage (tokens and the gateway's cost) reaches the caller instead of being discarded.
func TestSystemOneDecider_RouteReturnsUsage(t *testing.T) {
	server := genkitxtest.NewDecisionsServer(t, map[string]any{"route": map[string]any{"type": "choice", "choice": RouteKB, "confidence": 0.9}})
	server.ReportCost(reportedCost)

	decision, usage, err := systemOneDeciderOn(t, server).Route(context.Background(), RouteInput{Question: "chính sách?"})

	require.NoError(t, err)
	require.Equal(t, RouteKB, decision.Route)
	require.NotNil(t, usage.CostUSD)
	require.InDelta(t, reportedCost, *usage.CostUSD, 1e-12)
	require.Positive(t, usage.InputTokens)
}

func TestSystemOneDecider_CheckCitationsReturnsUsage(t *testing.T) {
	server := genkitxtest.NewDecisionsServer(t, map[string]any{"pair_0": noulAnswer(0.93), "pair_1": noulAnswer(0.08)})
	server.ReportCost(reportedCost)

	_, usage, err := systemOneDeciderOn(t, server).CheckCitations(context.Background(), citationPairs)

	require.NoError(t, err)
	require.NotNil(t, usage.CostUSD)
	require.InDelta(t, reportedCost, *usage.CostUSD, 1e-12)
	require.Positive(t, usage.OutputTokens)
}

func TestChatDecider_ReturnsUsage(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: `{"verdicts":[]}`, InputTokens: 42, OutputTokens: 7})
	resolved := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenAICompatible, BaseURL: server.URL, APIKey: "sk-test",
		KeyVersion: "v1", ModelRef: "test/fast", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat},
	}
	decider, err := pickDecider(context.Background(), genkitx.NewModelRegistry(genkitx.Config{CacheSize: 2}), resolved)
	require.NoError(t, err)

	_, usage, err := decider.CheckCitations(context.Background(), citationPairs)

	require.NoError(t, err)
	require.Equal(t, int64(42), usage.InputTokens, "tokens are passed through")
	require.Equal(t, int64(7), usage.OutputTokens)
	require.Nil(t, usage.CostUSD, "a provider that reports no cost leaves it unknown")
}

func TestChatDecider_RouteMakesNoCallAndReportsNoUsage(t *testing.T) {
	_, usage, err := chatDecider{}.Route(context.Background(), RouteInput{})

	require.NoError(t, err)
	require.Equal(t, genkitx.Usage{}, usage)
}
