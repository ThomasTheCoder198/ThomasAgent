package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	systemonex "github.com/firebase/genkit/go/plugins/systemone/exp"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
)

const (
	RouteSmalltalk  = config.RouteSmalltalk
	RouteKB         = "kb"
	RouteTool       = "tool"
	RouteOutOfScope = config.RouteOutOfScope

	pairQuestionPrefix     = "pair_"
	pairInstructions       = "Does `pairs[%d].evidence` support `pairs[%d].claim`? Answer yes only when the evidence states the claim."
	pairsStateKey          = "pairs"
	chatCheckPrompt        = "For each numbered pair, answer whether the evidence supports the claim. Answer yes only when the evidence states the claim.\n\n"
	chatCheckPairFormat    = "%d. Claim: %s\n   Evidence: %s\n"
	supportedProbability   = 1.0
	unsupportedProbability = 0.0
	chatCheckMaxTokens     = 512
)

// Decider answers the two small questions the run asks a decision model: which route a message needs (the pre-router,
// O3) and whether cited evidence supports a claim (the citation check, O4). Each call also reports what it spent
// (R6), even when it failed after the provider answered.
type Decider interface {
	Route(ctx context.Context, in RouteInput) (RouteDecision, genkitx.Usage, error)
	CheckCitations(ctx context.Context, pairs []CitationPair) ([]float64, genkitx.Usage, error)
}

type RouteInput struct {
	Question          string
	AgentInstructions string
	KBName            string
}

// RouteDecision is a verdict. Calibrated says whether the numbers are probabilities the router may trust (R16).
// Confidence is how concentrated the distribution is, not the probability of Route; Probabilities is the
// distribution itself and is empty when the decider reports none.
type RouteDecision struct {
	Route         string
	Confidence    float64
	Calibrated    bool
	Probabilities map[string]float64
}

// FastRoute reports whether the verdict's route is one the fast path may answer: kb and tool never are.
func (d RouteDecision) FastRoute() bool { return slices.Contains(fastRoutes, d.Route) }

// FastScore is how sure the decider is that no retrieval or tool is needed. smalltalk and out_of_scope lead to the
// same fast path, so a message split between them ("4 + 4 bằng mấy") counts both; confidence would read that split as
// doubt. Without a distribution it falls back to Confidence, the pre-distribution rule.
func (d RouteDecision) FastScore() float64 {
	if len(d.Probabilities) == 0 {
		return d.Confidence
	}
	var mass float64
	for _, route := range fastRoutes {
		mass += d.Probabilities[route]
	}
	return mass
}

// CitationPair is one claim and the evidence of every source its markers cite; SourceIDs are those sources.
type CitationPair struct {
	SourceIDs       []string
	Claim, Evidence string
}

// routeOption is the pre-router's question; the criteria are what Jev reads.
type routeOption string

func (routeOption) Criteria() map[routeOption]string {
	return map[routeOption]string{
		RouteSmalltalk:  "Lời chào, cảm ơn, hỏi thăm, hoặc nói chuyện không cần tra tài liệu",
		RouteKB:         "Cần thông tin trong tài liệu của tổ chức (chính sách, giá, quy trình, hợp đồng…)",
		RouteTool:       "Yêu cầu thực hiện một hành động trên hệ thống khác",
		RouteOutOfScope: "Câu hỏi ngoài phạm vi trợ lý của tổ chức này",
	}
}

type routeAnswer struct {
	Route systemonex.Choice[routeOption] `json:"route" jsonschema_description:"Tin nhắn mới nhất (question) cần đường xử lý nào?"`
}

type routeState struct {
	Question          string `json:"question"`
	AgentInstructions string `json:"agentInstructions"`
	KnowledgeBase     string `json:"knowledgeBase"`
}

type pairState struct {
	Claim    string `json:"claim"`
	Evidence string `json:"evidence"`
}

// systemoneDecider asks Jev typed questions; its probabilities are calibrated (R16).
type systemoneDecider struct {
	model genkitx.DecisionModel
}

func (d systemoneDecider) Route(ctx context.Context, in RouteInput) (RouteDecision, genkitx.Usage, error) {
	state := ai.NewUserMessage(ai.NewDataPart(routeState{Question: in.Question, AgentInstructions: in.AgentInstructions, KnowledgeBase: in.KBName}))
	out, resp, err := genkit.GenerateData[routeAnswer](ctx, d.model.G, ai.WithModelName(d.model.Name), ai.WithMessages(state))
	usage := genkitx.UsageOf(resp)
	if err != nil {
		return RouteDecision{}, usage, genkitx.ToAppError(err)
	}
	probabilities := make(map[string]float64, len(out.Route.Probabilities))
	for route, probability := range out.Route.Probabilities {
		probabilities[string(route)] = probability
	}
	return RouteDecision{Route: string(out.Route.Choice), Confidence: out.Route.Confidence, Calibrated: true, Probabilities: probabilities}, usage, nil
}

func (d systemoneDecider) CheckCitations(ctx context.Context, pairs []CitationPair) ([]float64, genkitx.Usage, error) {
	questions := make(map[string]systemonex.Question, len(pairs))
	states := make([]pairState, len(pairs))
	for i, pair := range pairs {
		questions[pairQuestionPrefix+strconv.Itoa(i)] = systemonex.NoulQuestion{Instructions: fmt.Sprintf(pairInstructions, i, i)}
		states[i] = pairState{Claim: pair.Claim, Evidence: pair.Evidence}
	}
	state := ai.NewUserMessage(ai.NewDataPart(map[string]any{pairsStateKey: states}))
	answers, resp, err := genkit.GenerateData[map[string]systemonex.Answer](ctx, d.model.G, ai.WithModelName(d.model.Name),
		ai.WithOutputSchema(systemonex.Schema(questions)), ai.WithMessages(state))
	usage := genkitx.UsageOf(resp)
	if err != nil {
		return nil, usage, genkitx.ToAppError(err)
	}
	probabilities := make([]float64, len(pairs))
	for i := range pairs {
		probabilities[i] = (*answers)[pairQuestionPrefix+strconv.Itoa(i)].Probability
	}
	return probabilities, usage, nil
}

// chatDecider is the fallback (spec §3.3): never routes, and checks citations with a structured yes/no.
type chatDecider struct {
	model genkitx.ChatModel
}

type chatVerdicts struct {
	Verdicts []struct {
		Index     int  `json:"index"`
		Supported bool `json:"supported"`
	} `json:"verdicts"`
}

func (chatDecider) Route(context.Context, RouteInput) (RouteDecision, genkitx.Usage, error) {
	return RouteDecision{Route: RouteKB}, genkitx.Usage{}, nil // uncalibrated: the full path, without a model call
}

func (d chatDecider) CheckCitations(ctx context.Context, pairs []CitationPair) ([]float64, genkitx.Usage, error) {
	prompt := chatCheckPrompt
	for i, pair := range pairs {
		prompt += fmt.Sprintf(chatCheckPairFormat, i, pair.Claim, pair.Evidence)
	}
	opts := append(d.model.Options(chatCheckMaxTokens), ai.WithMessages(ai.NewUserTextMessage(prompt)))
	out, resp, err := genkit.GenerateData[chatVerdicts](ctx, d.model.G, opts...)
	usage := genkitx.UsageOf(resp)
	if err != nil {
		return nil, usage, genkitx.ToAppError(err)
	}
	probabilities := slices.Repeat([]float64{supportedProbability}, len(pairs)) // a missing verdict never flags
	if out != nil {
		for _, verdict := range out.Verdicts {
			if verdict.Index >= 0 && verdict.Index < len(pairs) && !verdict.Supported {
				probabilities[verdict.Index] = unsupportedProbability
			}
		}
	}
	return probabilities, usage, nil
}

// NewDecider is pickDecider for callers outside the run (the eval sweep): the same choice, so an offline measurement
// uses the decider production would. The fallback is returned too; the caller checks Calibrated.
func NewDecider(ctx context.Context, registry ModelRegistry, m llmmodel.ResolvedModel) (Decider, error) {
	return pickDecider(ctx, registry, m)
}

// pickDecider is R16: System One for an assigned OpenRouter decision model. A chat.fast fallback remains
// uncalibrated even if its model advertises both chat and decision capabilities.
func pickDecider(ctx context.Context, registry ModelRegistry, m llmmodel.ResolvedModel) (Decider, error) {
	if m.FallbackFrom != llmmodel.RoleDecision && m.ProviderKind == llmmodel.KindOpenRouter && slices.Contains(m.Capabilities, llmmodel.CapabilityDecision) {
		model, err := registry.Decision(ctx, m)
		if err != nil {
			return nil, err
		}
		return systemoneDecider{model: model}, nil
	}
	model, err := registry.Chat(ctx, m)
	if err != nil {
		return nil, err
	}
	return chatDecider{model: model}, nil
}
