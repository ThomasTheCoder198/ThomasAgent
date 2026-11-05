package service

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// Span names and OpenInference attribute keys (B2-4); Phoenix renders these span kinds natively.
const (
	tracerName       = "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	spanChatRun      = "chat.run"
	spanLLMCall      = "llm.call"
	spanToolCall     = "tool.call"
	attrSpanKind     = "openinference.span.kind"
	spanKindAgent    = "AGENT"
	spanKindLLM      = "LLM"
	spanKindTool     = "TOOL"
	attrModelName    = "llm.model_name"
	attrProvider     = "llm.provider"
	attrTokensPrompt = "llm.token_count.prompt"
	attrTokensOutput = "llm.token_count.completion"
	attrTokensTotal  = "llm.token_count.total"
	attrInputValue   = "input.value"
	attrOutputValue  = "output.value"
	attrToolName     = "tool.name"
	attrToolSource   = "tool.source"
	attrToolPolicy   = "tool.policy"
	attrRequestID    = "request_id"
	attrOrgID        = "org_id"
	attrRunID        = "run_id"
	attrRole         = "thomas.role"
	attrRoute        = "thomas.route"
	attrChannel      = "thomas.channel"
	attrRunStatus    = "thomas.run_status"
	attrErrorCode    = "error_code"
)

// startRunSpan opens chat.run in the worker. Its parent is the API's server span: the W3C traceparent travels with
// the job (outbox column, then the stream entry), and the worker handler put it into ctx. The request id is the one
// stored on the run row, so the span is findable from the request even when the job carried no traceparent.
func (s *RunServiceImpl) startRunSpan(ctx context.Context, in worker.ExecuteInput) (context.Context, trace.Span) {
	orgID, _ := tenant.ID(ctx)
	reqID := in.Run.RequestID
	if reqID == "" {
		reqID = requestid.FromContext(ctx)
	}
	return s.tracer.Start(ctx, spanChatRun, trace.WithAttributes(
		attribute.String(attrSpanKind, spanKindAgent), attribute.String(attrRunID, in.Run.ID.String()),
		attribute.String(attrOrgID, orgID), attribute.String(attrRequestID, reqID),
	))
}

// requestID is the stored request id of the run's request (ctx carries the same value in the worker).
func (r *run) requestID() string {
	if r.in.Run.RequestID != "" {
		return r.in.Run.RequestID
	}
	return requestid.FromContext(r.parent)
}

// endRunSpan records how the run ended on the chat.run span that Execute opened; question and answer text only with
// CORE_LLM_LOG_CONTENT (R14).
func (r *run) endRunSpan(status convmodel.RunStatus, err error) {
	span := trace.SpanFromContext(r.parent)
	r.mu.Lock()
	usage, route := r.usage, r.in.Run.Route
	r.mu.Unlock()
	span.SetAttributes(attribute.String(attrRunStatus, string(status)), attribute.String(attrRoute, route),
		attribute.Int64(attrTokensPrompt, usage.InputTokens), attribute.Int64(attrTokensOutput, usage.OutputTokens))
	if r.resolved.ModelRef != "" {
		span.SetAttributes(attribute.String(attrModelName, r.resolved.ModelRef))
	}
	if r.svc.deps.LogContent {
		input, _ := calllog.SanitizeContent(string(attrInputValue), lastUserText(r.initialMessages()), r.svc.deps.LogContentMaxBytes)
		output, _ := calllog.SanitizeContent(string(attrOutputValue), r.answerSoFar(), r.svc.deps.LogContentMaxBytes)
		span.SetAttributes(attribute.String(attrInputValue, input), attribute.String(attrOutputValue, output))
	}
	if status == convmodel.RunStatusFailed && err != nil {
		code := codeOf(err)
		span.SetStatus(codes.Error, code)
		span.SetAttributes(attribute.String(attrErrorCode, code))
	}
}

// traceLLM records one finished model call as a child span with its real start and end.
func (r *run) traceLLM(call calllog.LLMCall, started time.Time) {
	_, span := r.svc.tracer.Start(r.ctx, spanLLMCall, trace.WithTimestamp(started), trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String(attrSpanKind, spanKindLLM), attribute.String(attrRunID, call.RunID),
			attribute.String(attrRequestID, r.requestID()),
			attribute.String(attrModelName, call.Model), attribute.String(attrProvider, call.Provider),
			attribute.String(attrRole, call.Role), attribute.Int64(attrTokensPrompt, call.InputTokens),
			attribute.Int64(attrTokensOutput, call.OutputTokens), attribute.Int64(attrTokensTotal, call.InputTokens+call.OutputTokens),
		))
	if call.Content.Prompt != "" {
		input, _ := calllog.SanitizeContent(string(attrInputValue), call.Content.Prompt, r.svc.deps.LogContentMaxBytes)
		span.SetAttributes(attribute.String(attrInputValue, input))
	}
	if call.Content.Response != "" {
		output, _ := calllog.SanitizeContent(string(attrOutputValue), call.Content.Response, r.svc.deps.LogContentMaxBytes)
		span.SetAttributes(attribute.String(attrOutputValue, output))
	}
	if call.ErrorCode != "" {
		span.SetStatus(codes.Error, call.ErrorCode)
		span.SetAttributes(attribute.String(attrErrorCode, call.ErrorCode))
	}
	span.End(trace.WithTimestamp(started.Add(call.Duration)))
}

// traceTool records one finished tool call, KB or App, with its source and policy (R21); tool payloads are document or
// App content and never go on a span.
func (r *run) traceTool(tool OfferedTool, started, finished time.Time, err error) {
	_, span := r.svc.tracer.Start(r.ctx, spanToolCall, trace.WithTimestamp(started), trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String(attrSpanKind, spanKindTool), attribute.String(attrToolName, tool.ModelName),
			attribute.String(attrToolSource, string(tool.Kind)), attribute.String(attrToolPolicy, string(tool.Policy)),
			attribute.String(attrRunID, r.in.Run.ID.String()), attribute.String(attrRequestID, r.requestID())))
	if err != nil {
		code := toolErrorText(err)
		span.SetStatus(codes.Error, code)
		span.SetAttributes(attribute.String(attrErrorCode, code))
	}
	span.End(trace.WithTimestamp(finished))
}
