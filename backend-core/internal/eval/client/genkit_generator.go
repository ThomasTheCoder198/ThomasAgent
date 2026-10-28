package client

import (
	"context"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
)

// GenkitGenerator is the judge's model call over the shared Genkit registry (the same one chat uses).
type GenkitGenerator struct{ registry genkitx.ModelRegistry }

func NewGenkitGenerator(registry genkitx.ModelRegistry) GenkitGenerator {
	return GenkitGenerator{registry: registry}
}

func (g GenkitGenerator) Generate(ctx context.Context, m llmmodel.ResolvedModel, req service.GenerateRequest) (service.GenerateResult, error) {
	chat, err := g.registry.Chat(ctx, m)
	if err != nil {
		return service.GenerateResult{}, err
	}
	callCtx, attempts := genkitx.WithAttempts(ctx)
	options := append(chat.Options(req.MaxOutputTokens),
		ai.WithMessages(ai.NewSystemTextMessage(req.System), ai.NewUserTextMessage(req.Prompt)))
	resp, err := genkit.Generate(callCtx, chat.G, options...)
	result := service.GenerateResult{Usage: genkitx.UsageOf(resp), Attempts: attempts.Count()}
	if err != nil {
		return result, genkitx.ToAppError(err)
	}
	result.Text = resp.Text()
	return result, nil
}
