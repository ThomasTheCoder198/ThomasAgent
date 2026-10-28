package service

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	systemonex "github.com/firebase/genkit/go/plugins/systemone/exp"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	probePrompt          = "Xin chào"
	probeMaxOutputTokens = 16
	probeRole            = "probe"
	reasonNotTestable    = "not_testable_in_core"
	detailReasonKey      = "reason"
	// probeCallKeyPrefix starts the ledger key of a Test call; the suffix is a fresh uuid, so each Test is its own row (R4).
	probeCallKeyPrefix = "probe:"
	logLedgerFailed    = "model probe ledger write failed"
	fieldProbeModel    = "model"
)

// probeDecision is the smallest System One question: one yes/no.
type probeDecision struct {
	Greeting systemonex.Noul `json:"greeting" jsonschema_description:"Is this message a greeting?"`
}

type ModelProbeResolver interface {
	ResolveModel(ctx context.Context, modelID uuid.UUID) (model.ResolvedModel, error)
}

type ProbeModels interface {
	Chat(ctx context.Context, m model.ResolvedModel) (genkitx.ChatModel, error)
	Decision(ctx context.Context, m model.ResolvedModel) (genkitx.DecisionModel, error)
}

type LLMCallLogger interface {
	LLM(ctx context.Context, call calllog.LLMCall)
}

type ProbeResult struct {
	LatencyMS int64
}

// ModelProbeService is the Settings page's Test button: one tiny real call to a chat or decision model. It is built
// with a registry that has no retry budget, so one Test is one attempt and the timeout is its only bound.
type ModelProbeService interface {
	Probe(ctx context.Context, modelID uuid.UUID) (ProbeResult, error)
}

type ModelProbeServiceImpl struct {
	resolver ModelProbeResolver
	models   ProbeModels
	calls    LLMCallLogger
	ledger   usageservice.LedgerService
	timeout  time.Duration
	log      *slog.Logger
}

// NewModelProbeService builds the Test button. A nil ledger records nothing. log reports a failed ledger write, which
// never fails the probe.
func NewModelProbeService(resolver ModelProbeResolver, models ProbeModels, calls LLMCallLogger, ledger usageservice.LedgerService, timeout time.Duration, log *slog.Logger) ModelProbeService {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &ModelProbeServiceImpl{resolver: resolver, models: models, calls: calls, ledger: ledger, timeout: timeout, log: log}
}

func (s *ModelProbeServiceImpl) Probe(ctx context.Context, modelID uuid.UUID) (ProbeResult, error) {
	resolved, err := s.resolver.ResolveModel(ctx, modelID)
	if err != nil {
		return ProbeResult{}, err
	}
	var call func(context.Context, model.ResolvedModel) (genkitx.Usage, error)
	switch {
	case slices.Contains(resolved.Capabilities, model.CapabilityChat):
		call = s.probeChat
	case slices.Contains(resolved.Capabilities, model.CapabilityDecision):
		call = s.probeDecision
	default: // embedding and rerank models belong to ragx's registry
		return ProbeResult{}, errors.ErrLLMModelCapabilityMismatch.WithDetails(map[string]any{detailReasonKey: reasonNotTestable})
	}
	callCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	callCtx, attempts := genkitx.WithAttempts(callCtx)
	start := time.Now()
	usage, err := call(callCtx, resolved)
	elapsed := time.Since(start)
	err = genkitx.ToAppError(err)
	// The log line carries the cost the provider reported (0 when it priced nothing), the same figure the ledger row
	// starts from, so the two stay comparable.
	var cost float64
	if usage.CostUSD != nil {
		cost = *usage.CostUSD
	}
	s.calls.LLM(callCtx, calllog.LLMCall{
		Provider: string(resolved.ProviderKind), Model: resolved.ModelRef, Role: probeRole,
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		CachedTokens: usage.CachedTokens, ReasoningTokens: usage.ReasoningTokens, CostUSD: cost, Duration: elapsed,
		Attempt: attempts.Count(), ErrorCode: codeOf(err),
	})
	s.record(ctx, resolved, usage, attempts.Count(), elapsed, codeOf(err))
	if err != nil {
		return ProbeResult{}, err
	}
	return ProbeResult{LatencyMS: elapsed.Milliseconds()}, nil
}

// record puts the Test call on the ledger (R2): a probe is a platform call with no run. It runs on the request's
// context without its cancellation, because the probe's own timeout is the common failure and its spend still counts.
func (s *ModelProbeServiceImpl) record(ctx context.Context, m model.ResolvedModel, usage genkitx.Usage, attempts int, elapsed time.Duration, errorCode string) {
	if s.ledger == nil {
		return
	}
	ctx, cancel := context.WithTimeout(tenant.WithID(context.WithoutCancel(ctx), tenant.PlatformID), s.timeout)
	defer cancel()
	providerID := m.ProviderID
	_, _, err := s.ledger.Record(ctx, usageservice.LedgerCall{
		CallKey: probeCallKeyPrefix + uuid.NewString(), ProviderID: &providerID, Provider: string(m.ProviderKind), ModelRef: m.ModelRef,
		Role: probeRole, Usage: usage, Attempts: attempts, KeyOwnerTenantID: m.ProviderTenantID, ErrorCode: errorCode, Duration: elapsed,
	})
	if err != nil {
		s.log.WarnContext(ctx, logLedgerFailed, fieldProbeModel, m.ModelRef, logging.FieldError, err.Error())
	}
}

func (s *ModelProbeServiceImpl) probeChat(ctx context.Context, m model.ResolvedModel) (genkitx.Usage, error) {
	chat, err := s.models.Chat(ctx, m)
	if err != nil {
		return genkitx.Usage{}, err
	}
	opts := append(chat.Options(probeMaxOutputTokens), ai.WithMessages(ai.NewUserTextMessage(probePrompt)))
	resp, err := genkit.Generate(ctx, chat.G, opts...)
	return genkitx.UsageOf(resp), err
}

func (s *ModelProbeServiceImpl) probeDecision(ctx context.Context, m model.ResolvedModel) (genkitx.Usage, error) {
	decision, err := s.models.Decision(ctx, m)
	if err != nil {
		return genkitx.Usage{}, err
	}
	_, resp, err := genkit.GenerateData[probeDecision](ctx, decision.G, ai.WithModelName(decision.Name),
		ai.WithMessages(ai.NewUserTextMessage(probePrompt)))
	return genkitx.UsageOf(resp), err
}

func codeOf(err error) string {
	if err == nil {
		return ""
	}
	return string(errors.CodeOf(err))
}
