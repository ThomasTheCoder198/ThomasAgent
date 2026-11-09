package genkitx_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

func generate(t *testing.T, m genkitx.ChatModel, stream func(*ai.ModelResponseChunk) error, extra ...ai.GenerateOption) *ai.ModelResponse {
	t.Helper()
	opts := append(m.Options(64), ai.WithMessages(ai.NewUserTextMessage("hi")))
	opts = append(opts, extra...)
	if stream != nil {
		opts = append(opts, ai.WithStreaming(func(_ context.Context, c *ai.ModelResponseChunk) error { return stream(c) }))
	}
	resp, err := genkit.Generate(context.Background(), m.G, opts...)
	require.NoError(t, err)
	return resp
}

func echoTool(g *genkit.Genkit) ai.Tool {
	type in struct {
		Q string `json:"q"`
	}
	return genkit.DefineTool(g, "lookup", "looks something up", func(_ *ai.ToolContext, i in) (string, error) { return i.Q, nil })
}

func TestRegistry_AnthropicChatStreamToolAndUsageThroughACustomBaseURL(t *testing.T) {
	server := genkitxtest.NewAnthropicServer(t,
		genkitxtest.Turn{Text: "hello there", InputTokens: 11, OutputTokens: 5},
		genkitxtest.Turn{Text: "streamed words", InputTokens: 7, OutputTokens: 3},
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "toolu_1", Name: "lookup", Arguments: `{"q":"x"}`}}, InputTokens: 4, OutputTokens: 2},
	)
	registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize})
	m, err := registry.Chat(context.Background(), resolved(llmmodel.KindAnthropic, server.URL+"/anthropic", "sk-ant-secret", "v1"))
	require.NoError(t, err)
	require.Equal(t, "anthropic/test/model", m.Name)

	resp := generate(t, m, nil)
	require.Equal(t, "hello there", resp.Text())
	usage := genkitx.UsageOf(resp)
	require.EqualValues(t, 11, usage.InputTokens)
	require.EqualValues(t, 5, usage.OutputTokens)

	var chunks []string
	streamed := generate(t, m, func(c *ai.ModelResponseChunk) error { chunks = append(chunks, c.Text()); return nil })
	require.Equal(t, "streamed words", streamed.Text())
	require.Greater(t, len(chunks), 1)

	tooled := generate(t, m, nil, ai.WithTools(echoTool(m.G)), ai.WithReturnToolRequests(true))
	require.Len(t, tooled.ToolRequests(), 1)
	require.Equal(t, "lookup", tooled.ToolRequests()[0].ToolRequest.Name)

	requests := server.Requests()
	require.Equal(t, "/anthropic/v1/messages", requests[0].Path)
	require.Equal(t, "sk-ant-secret", requests[0].Header.Get("X-Api-Key"))
	require.EqualValues(t, 64, requests[0].Body["max_tokens"], "the run's output cap reaches the provider")
	for _, request := range requests {
		require.NotContains(t, strings.ToLower(request.Header.Get("Authorization")), "sk-ant-secret")
	}
}

func TestRegistry_AnthropicDefaultBaseURLDropsTheVersionSegmentTheSDKAdds(t *testing.T) {
	registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize})
	for base, want := range map[string]string{
		"https://api.anthropic.com/v1":  "https://api.anthropic.com",
		"https://api.anthropic.com/v1/": "https://api.anthropic.com",
		"http://x/anthropic":            "http://x/anthropic",
		"":                              "https://api.anthropic.com",
	} {
		require.Equal(t, want, genkitx.AnthropicEndpoint(base), base)
	}
	_, err := registry.Chat(context.Background(), resolved(llmmodel.KindAnthropic, "", "", "v1"))
	require.ErrorIs(t, err, errors.ErrLLMProviderRejected, "no stored key, no request")
}

func TestRegistry_AnthropicInstanceFollowsKeyVersionAndUsesTheOutboundClient(t *testing.T) {
	server := genkitxtest.NewAnthropicServer(t, genkitxtest.Turn{Text: "a"}, genkitxtest.Turn{Text: "b"})
	attempts := 0
	registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize,
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			attempts++
			return http.DefaultTransport.RoundTrip(r)
		})}})
	old, err := registry.Chat(context.Background(), resolved(llmmodel.KindAnthropic, server.URL, "sk-old", "v1"))
	require.NoError(t, err)
	rotated, err := registry.Chat(context.Background(), resolved(llmmodel.KindAnthropic, server.URL, "sk-new", "v2"))
	require.NoError(t, err)
	require.NotSame(t, old.G, rotated.G)
	generate(t, old, nil)
	generate(t, rotated, nil)
	require.Equal(t, 2, attempts, "the guarded client carries every provider call")
	require.Equal(t, "sk-old", server.Requests()[0].Header.Get("X-Api-Key"))
	require.Equal(t, "sk-new", server.Requests()[1].Header.Get("X-Api-Key"))
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRegistry_GoogleChatStreamToolAndUsage(t *testing.T) {
	server := genkitxtest.NewGoogleServer(t,
		genkitxtest.Turn{Text: "hello gemini", InputTokens: 9, OutputTokens: 4},
		genkitxtest.Turn{Text: "streamed gemini words", InputTokens: 6, OutputTokens: 3},
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "c1", Name: "lookup", Arguments: `{"q":"x"}`}}, InputTokens: 3, OutputTokens: 1},
	)
	registry := genkitx.NewModelRegistry(genkitx.Config{CacheSize: testCacheSize})
	m, err := registry.Chat(context.Background(), resolved(llmmodel.KindGoogle, server.URL+"/v1beta", "g-secret", "v1"))
	require.NoError(t, err)
	require.Equal(t, "googleai/test/model", m.Name)

	resp := generate(t, m, nil)
	require.Equal(t, "hello gemini", resp.Text())
	require.EqualValues(t, 9, genkitx.UsageOf(resp).InputTokens)
	require.EqualValues(t, 4, genkitx.UsageOf(resp).OutputTokens)

	var chunks int
	streamed := generate(t, m, func(*ai.ModelResponseChunk) error { chunks++; return nil })
	require.Equal(t, "streamed gemini words", streamed.Text())
	require.Greater(t, chunks, 1)

	tooled := generate(t, m, nil, ai.WithTools(echoTool(m.G)), ai.WithReturnToolRequests(true))
	require.Len(t, tooled.ToolRequests(), 1)

	request := server.Requests()[0]
	require.Equal(t, "g-secret", request.Header.Get("X-Goog-Api-Key"))
	require.NotContains(t, request.Path, "g-secret")
	generation, _ := request.Body["generationConfig"].(map[string]any)
	require.EqualValues(t, 64, generation["maxOutputTokens"])
}
