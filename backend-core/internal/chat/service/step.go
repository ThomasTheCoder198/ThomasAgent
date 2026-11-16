package service

import (
	"context"
	"encoding/json"
	"time"
	"unicode/utf8"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

type stepResult struct {
	response *ai.ModelResponse
	reasoned bool
}

// modelStep streams one model call: reasoning and text become events as they arrive; tool requests come back
// unexecuted (R4, contract test 2b-1).
func (r *run) modelStep(messages []*ai.Message, tools []ai.ToolRef) (stepResult, error) {
	baseSystem := r.baseSystemPrompt()
	summary := r.summaryBlock()
	system := baseSystem + summary
	opts := append(r.chat.Options(r.svc.deps.Config.MaxOutputTokens),
		ai.WithMessages(append([]*ai.Message{ai.NewSystemTextMessage(system)}, messages...)...),
		ai.WithReturnToolRequests(true))
	if len(tools) > 0 {
		opts = append(opts, ai.WithTools(tools...))
	}
	step := r.beginStep()
	callKey := r.nextCallKey()
	started := r.svc.deps.Now()
	stream := &answerStream{r: r}
	var response *ai.ModelResponse
	var streamErr error
	callCtx, attempts := genkitx.WithAttempts(r.ctx)
	for value, err := range genkit.GenerateStream(callCtx, r.chat.G, opts...) {
		if err != nil {
			streamErr = err
			break
		}
		if value.Done {
			response = value.Response
			break
		}
		for _, part := range value.Chunk.Content {
			stream.part(part)
		}
	}
	stream.end()
	usage := genkitx.UsageOf(response)
	err := r.stepError(streamErr, response)
	r.addUsage(r.logLLM(step, callKey, r.role, r.resolved, usage, llmTiming{started: started, firstChunk: stream.firstChunk, attempts: attempts.Count()},
		finishReason(response), err, calllog.LLMContent{Prompt: lastUserText(messages), Response: responseText(response)}))
	outcome := outcomeSuccess
	if err != nil {
		outcome = outcomeError
	}
	r.recordStep(step, stepKindModel, r.resolved.ModelRef, outcome, err, usage, started, modelDetail{
		PromptRunes:  promptRunes{System: utf8.RuneCountInString(baseSystem), History: historyPromptRunes(messages), Summary: utf8.RuneCountInString(summary)},
		ToolsOffered: toolNames(tools),
	})
	if err != nil {
		return stepResult{}, err
	}
	return stepResult{response: response, reasoned: stream.reasoned}, nil
}

func historyPromptRunes(messages []*ai.Message) int {
	total := 0
	for _, message := range messages {
		for _, part := range message.Content {
			if part == nil {
				continue
			}
			total += utf8.RuneCountInString(part.Text)
			if part.ToolRequest != nil {
				total += runeCountPayload(part.ToolRequest.Input)
			}
			if part.ToolResponse != nil {
				total += runeCountPayload(part.ToolResponse.Output)
			}
		}
	}
	return total
}

func runeCountPayload(value any) int {
	if value == nil {
		return 0
	}
	if text, ok := value.(string); ok {
		return utf8.RuneCountInString(text)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return 0
	}
	return utf8.RuneCount(encoded)
}

func toolNames(tools []ai.ToolRef) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name())
	}
	return names
}

// llmTiming is what llm.call needs to know about when a model call ran: its start, the first streamed chunk (zero
// when nothing streamed) and how many HTTP attempts the SDK made.
type llmTiming struct {
	started, firstChunk time.Time
	attempts            int
}

func (t llmTiming) ttft() time.Duration {
	if t.firstChunk.IsZero() {
		return 0
	}
	return t.firstChunk.Sub(t.started)
}

// answerStream turns the chunks of one model call into events and keeps the reasoning and text parts it has open.
type answerStream struct {
	r                *run
	reasoningID      string
	reasoningStarted time.Time
	textID           string
	reasoned         bool
	firstChunk       time.Time
}

func (s *answerStream) part(part *ai.Part) {
	if s.firstChunk.IsZero() && (part.IsReasoning() || part.IsText()) && part.Text != "" {
		s.firstChunk = s.r.svc.deps.Now()
	}
	switch {
	case part.IsReasoning() && part.Text != "":
		s.reasoning(part.Text)
	case part.IsText() && part.Text != "":
		s.text(part.Text)
	}
}

func (s *answerStream) reasoning(delta string) {
	if s.reasoningID == "" {
		s.reasoningID, s.reasoningStarted, s.reasoned = s.r.nextID(idPrefixReason), s.r.svc.deps.Now(), true
		s.r.emit(model.ReasoningStart{ID: s.reasoningID})
	}
	s.r.emit(model.ReasoningDelta{ID: s.reasoningID, Delta: delta})
}

func (s *answerStream) text(delta string) {
	s.closeReasoning()
	if s.textID == "" {
		s.textID = s.r.nextID(idPrefixText)
		s.r.markFirstToken()
		s.r.emit(model.TextStart{ID: s.textID})
	}
	s.r.emit(model.TextDelta{ID: s.textID, Delta: delta})
}

func (s *answerStream) closeReasoning() {
	if s.reasoningID == "" {
		return
	}
	s.r.emit(model.ReasoningEnd{ID: s.reasoningID, DurationMS: s.r.svc.deps.Now().Sub(s.reasoningStarted).Milliseconds()})
	s.reasoningID = ""
}

// end closes whatever the call left open, so a stopped or failed call still leaves complete parts.
func (s *answerStream) end() {
	s.closeReasoning()
	if s.textID != "" {
		s.r.emit(model.TextEnd{ID: s.textID})
	}
}

// stepError maps what a model call ended with to the catalog. A run context that ended (Stop, deadline, cap, lease)
// is reported as the cancellation it is: the caller decides from the cause what it means.
func (r *run) stepError(streamErr error, response *ai.ModelResponse) error {
	if r.ctx.Err() != nil {
		return context.Canceled
	}
	err := genkitx.ToAppError(streamErr)
	if err == nil && response == nil { // the stream ended without a final response: a broken provider
		err = errors.ErrProviderUnavailable
	}
	if err == nil && r.noTools && len(response.ToolRequests()) > 0 {
		// A provider must not turn a tool-free fast answer into another model step or a tool response.
		err = errors.ErrProviderUnavailable
	}
	return err
}

func (r *run) markFirstToken() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ttft == 0 {
		r.ttft = r.svc.deps.Now().Sub(r.started)
	}
}

func responseText(resp *ai.ModelResponse) string {
	if resp == nil {
		return ""
	}
	return resp.Text()
}

func finishReason(resp *ai.ModelResponse) string {
	if resp == nil {
		return ""
	}
	return string(resp.FinishReason)
}

// logLLM writes llm.call (content stays off unless CORE_LLM_LOG_CONTENT; calllog applies the switch) and puts the call
// on the cost ledger. step is the number beginStep reserved for the logical step the call belongs to. It runs on the
// run context's values, so the call carries the run's request id. The usage it returns is what the run adds to its
// totals: the tokens, and the cost the ledger priced (R3).
func (r *run) logLLM(step int, callKey string, role llmmodel.Role, m llmmodel.ResolvedModel, usage genkitx.Usage, timing llmTiming, finish string, err error, content ...calllog.LLMContent) genkitx.Usage {
	var cost float64
	if usage.CostUSD != nil {
		cost = *usage.CostUSD
	}
	call := calllog.LLMCall{
		RunID: r.in.Run.ID.String(), Step: step, Provider: string(m.ProviderKind), Model: m.ModelRef,
		Role: string(role), InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		CachedTokens: usage.CachedTokens, ReasoningTokens: usage.ReasoningTokens, CostUSD: cost,
		Duration: r.svc.deps.Now().Sub(timing.started), TTFT: timing.ttft(), Attempt: timing.attempts, FinishReason: finish,
	}
	if err != nil {
		call.ErrorCode = stepErrorCode(err)
	}
	if r.svc.deps.LogContent && len(content) > 0 {
		call.Content = content[0]
	}
	r.svc.deps.Calls.LLM(context.WithoutCancel(r.ctx), call)
	r.traceLLM(call, timing.started)
	return r.recordLedger(callKey, call, m, usage, timing)
}

// recordLedger writes one LLM call to the ledger (R2) and returns the usage to add to the run. It is not fenced by the
// lease and survives a cancelled run context (R5): the money is spent even when the run stops. A failure is logged and
// never fails the run (R4).
func (r *run) recordLedger(callKey string, call calllog.LLMCall, m llmmodel.ResolvedModel, usage genkitx.Usage, timing llmTiming) genkitx.Usage {
	ledger := r.svc.deps.Ledger
	if ledger == nil {
		return usage
	}
	runID, conversationID, providerID := r.in.Run.ID, r.in.Run.ConversationID, m.ProviderID
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), r.svc.deps.Config.FinishTimeout)
	defer cancel()
	entry, recorded, err := ledger.Record(ctx, usageservice.LedgerCall{
		CallKey: callKey, RunID: &runID, ConversationID: &conversationID, ProviderID: &providerID, Step: call.Step,
		Provider: call.Provider, ModelRef: call.Model, Role: call.Role, Usage: usage, Attempts: timing.attempts,
		KeyOwnerTenantID: m.ProviderTenantID, ErrorCode: call.ErrorCode, Duration: call.Duration, TTFT: call.TTFT,
		WidgetID: r.widget, VisitorID: r.visitor, MCPKeyID: r.mcpKey,
	})
	if err != nil {
		r.svc.deps.Log.WarnContext(r.ctx, logLedgerFailed, logging.FieldRunID, runID, logging.FieldError, err.Error())
	}
	return billedUsage(usage, entry, recorded, err)
}

// billedUsage is the usage a call adds to the run totals. Tokens always count. The cost is the ledger entry's priced
// one (R3); a call on an org's key (D6) is not on the ledger and adds none; a ledger that failed leaves the provider's
// own figure, so spend that could not be written is still counted toward the run cap.
func billedUsage(usage genkitx.Usage, entry usagemodel.Entry, recorded bool, err error) genkitx.Usage {
	if err != nil {
		return usage
	}
	usage.CostUSD = nil
	if recorded {
		usage.CostUSD = entry.CostUSD
	}
	return usage
}
