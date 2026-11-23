package service

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	messageIDMaxLen = 128
	roleUser        = "user"
	roleAssistant   = "assistant"
	fieldMessage    = "message"
	fieldParts      = "message.parts"
	fieldMessageID  = "messageId"
	fieldTrigger    = "trigger"
	detailRole      = "role"
)

// RunService is the agent run. Execute is the chat.runs executor of `core worker`: it runs one claimed run (amendment
// W, ruling PW-2b4). Validate, CheckBudget and CheckModel are the pre-run checks the chat endpoint makes before
// BeginRun, so a bad request, a spent daily budget or a model that cannot serve it is a plain JSON error instead of a
// failed run (index R5).
type RunService interface {
	worker.Executor
	Validate(req model.ChatRequest) error
	CheckBudget(ctx context.Context) error
	CheckModel(ctx context.Context, agentID uuid.UUID, requestedModelID *uuid.UUID) error
	CheckImages(ctx context.Context, agentID uuid.UUID, requestedModelID *uuid.UUID, files []model.FilePart) error
}

// RateMetrics counts a refusal by limit name (metrics.Metrics satisfies it); the visitor is never a label.
type RateMetrics interface {
	ObserveWidgetRateLimited(limit string)
}

type RunDeps struct {
	// ToolLimiter and WidgetToolCallsPerHour meter a visitor's calls per tool on the widget channel
	// (CORE_WIDGET_TOOL_CALLS_PER_VISITOR_PER_HOUR); a nil limiter or a zero count means no quota.
	ToolLimiter            ratelimit.Limiter
	WidgetToolCallsPerHour int
	// MCPToolCallsPerKeyPerHour is the same quota per MCP key and tool (CORE_MCP_SERVER_TOOL_CALLS_PER_KEY_PER_HOUR);
	// the limiter is shared with the widget quota.
	MCPToolCallsPerKeyPerHour int
	// Metrics counts quota refusals; nil counts nothing.
	Metrics RateMetrics
	// SnippetMaxRunes cuts the snippet a widget run stores in its source locators (CORE_WIDGET_SNIPPET_MAX_RUNES); 0 = no cut.
	SnippetMaxRunes int
	Store           RunStore
	Agents          AgentReader
	Models          ModelResolver
	Registry        ModelRegistry
	Tools           ToolCaller
	// AppTools supplies the Agent's Custom App tools; nil means the run offers the KB tools alone.
	AppTools AppToolSource
	// ExternalTools supplies the Agent's MCP tools; nil means the run offers none.
	ExternalTools ExternalToolSource
	// ExternalCalls makes the run's MCP caller; nil means an offered MCP tool is refused like an unknown one.
	ExternalCalls ExternalCallerFactory
	// Attachments reads the conversation's files for the prompt (R7); nil means every file reads as expired.
	Attachments AttachmentResolver
	// AttachmentTools runs attachment_search; nil means the tool fails as unavailable.
	AttachmentTools AttachmentSearcher
	// AttachmentMaxPerMessage is CORE_ATTACHMENT_MAX_PER_MESSAGE; 0 skips the check.
	AttachmentMaxPerMessage int
	// Vision describes images for a model that cannot see; nil means none can, so such an image reads as a notice.
	Vision VisionDescriber
	// KBTools supplies the KB tool definitions of each run (ragx's manifest, with the embedded fallback); nil means the
	// embedded definitions.
	KBTools KBToolSource
	// Apps calls an App tool; AppTools without Apps offers no App tool, so a run never names a tool it cannot call.
	Apps AppCaller
	// Audit and AuditDB write the audit row of every tool call (R20); a nil Audit records nothing.
	Audit   ToolAuditor
	AuditDB postgres.DBTX
	Calls   CallLogger
	// Ledger puts every LLM call of a run on the cost ledger (R2); nil records nothing and the run counts the
	// provider's own cost.
	Ledger usageservice.LedgerService
	// Budget supplies the daily check and the run cap (D1, D2); nil means no caps.
	Budget      BudgetGuard
	Config      config.ChatConfig
	ToolTimeout time.Duration
	// ApprovalTTL is how long a parked `ask` call waits for the owner (CORE_TOOL_APPROVAL_TTL, R4).
	ApprovalTTL time.Duration
	// DecisionTimeout bounds one decision call (CORE_LLM_DECISION_TIMEOUT); a slower decider counts as a failed one.
	DecisionTimeout time.Duration
	Log             *slog.Logger
	Now             func() time.Time
	// Tracer opens chat.run, llm.call and tool.call (B2-4); nil traces nothing.
	Tracer trace.Tracer
	// LogContent is CORE_LLM_LOG_CONTENT: prompt and answer text in llm.call logs and span attributes (R14).
	LogContent bool
	// LogContentMaxBytes is CORE_LLM_LOG_CONTENT_MAX_BYTES, shared by call logs and span content.
	LogContentMaxBytes int
}

type RunServiceImpl struct {
	deps RunDeps
	// kbSource gives each run its KB tools.
	kbSource KBToolSource
	tracer   trace.Tracer
}

func NewRunService(deps RunDeps) (RunService, error) {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.KBTools == nil {
		embedded, err := KBToolDefs()
		if err != nil {
			return nil, err
		}
		deps.KBTools = staticKBSource(embedded)
	}
	tracer := deps.Tracer
	if tracer == nil {
		tracer = noop.NewTracerProvider().Tracer(tracerName)
	}
	return &RunServiceImpl{deps: deps, kbSource: deps.KBTools, tracer: tracer}, nil
}

// Validate checks the shape of a chat request. Failures are VALIDATION_FAILED with the offending field.
func (s *RunServiceImpl) Validate(req model.ChatRequest) error {
	if isPublicChannel(req.Channel) && len(req.Message.Files) > 0 {
		return errors.FieldError(fieldParts, errors.FieldCodeInvalid) // R2: files are an app-channel feature
	}
	if !publicShapeAllowed(req) {
		return errors.FieldError(fieldTrigger, errors.FieldCodeInvalid)
	}
	if limit := s.deps.AttachmentMaxPerMessage; limit > 0 && len(req.Message.Files) > limit {
		return errors.ErrAttachmentLimitReached.WithDetails(map[string]any{attachmentmodel.DetailScope: attachmentmodel.ScopeMessage})
	}
	return s.validateShape(req)
}

func (s *RunServiceImpl) validateShape(req model.ChatRequest) error {
	if req.Continuation != nil {
		return validateContinuation(req)
	}
	switch req.Trigger {
	case model.TriggerSubmit:
		text := strings.TrimSpace(req.Message.Text)
		if text == "" {
			return errors.FieldError(fieldMessage, errors.FieldCodeRequired)
		}
		if utf8.RuneCountInString(text) > s.deps.Config.MessageMaxRunes || req.Message.ID == "" ||
			len(req.Message.ID) > messageIDMaxLen {
			return errors.FieldError(fieldMessage, errors.FieldCodeInvalid)
		}
	case model.TriggerRegenerate:
		if req.MessageID == "" || len(req.MessageID) > messageIDMaxLen {
			return errors.FieldError(fieldMessageID, errors.FieldCodeRequired)
		}
	default:
		return errors.FieldError(fieldTrigger, errors.FieldCodeInvalid)
	}
	return nil
}

// isPublicChannel: the widget and MCP callers are outside the org and untrusted, so they share the tool filters, the
// prompt discipline and the per-caller quotas.
func isPublicChannel(c model.Channel) bool { return c == model.ChannelWidget || c == model.ChannelMCP }

// publicShapeAllowed: the public routes offer only a plain submit with the Agent's own model, so no steer, approval,
// regenerate or model pick reaches a widget or MCP run. Every other channel is unrestricted here.
func publicShapeAllowed(req model.ChatRequest) bool {
	return !isPublicChannel(req.Channel) || (req.Continuation == nil && req.Trigger == model.TriggerSubmit && req.ModelID == nil)
}

// validateContinuation checks the shape of an approval continuation: the DTO already read and paired the decisions, and
// the message is the assistant's, so it has no text to measure.
func validateContinuation(req model.ChatRequest) error {
	if req.Trigger != model.TriggerSubmit || len(req.Continuation.Decisions) == 0 ||
		req.Continuation.AssistantMessageID == "" || len(req.Continuation.AssistantMessageID) > messageIDMaxLen {
		return errors.FieldError(fieldMessage, errors.FieldCodeInvalid)
	}
	return nil
}

// CheckBudget is D1: a new run is refused once today's spend has reached the daily cap. It is a check, not a
// reservation, so runs already going may still push the day past the cap. No Budget means no cap.
func (s *RunServiceImpl) CheckBudget(ctx context.Context) error {
	if s.deps.Budget == nil {
		return nil
	}
	return s.deps.Budget.CheckDaily(ctx)
}

// CheckModel proves the chat model of a would-be run is usable now: the Agent exists and the model resolves, can chat
// with tools and has a provider adapter. The worker repeats the resolution when the run executes.
func (s *RunServiceImpl) CheckModel(ctx context.Context, agentID uuid.UUID, requestedModelID *uuid.UUID) error {
	agent, err := s.deps.Agents.Get(ctx, agentID)
	if err != nil {
		return err
	}
	_, _, err = s.chatModel(ctx, agent, requestedModelID)
	return err
}

// chatModel follows B2-8: the request's model, then the Agent's override, then the org/platform role.
func (s *RunServiceImpl) chatModel(ctx context.Context, agent agentmodel.Agent, requested *uuid.UUID) (llmmodel.ResolvedModel, genkitx.ChatModel, error) {
	var resolved llmmodel.ResolvedModel
	var err error
	switch override, ok := agent.ModelOverrides[llmmodel.RoleChatDefault]; {
	case requested != nil:
		resolved, err = s.deps.Models.ResolveModel(ctx, *requested)
	case ok:
		resolved, err = s.deps.Models.ResolveModel(ctx, override)
	default:
		resolved, err = s.deps.Models.Resolve(ctx, llmmodel.RoleChatDefault)
	}
	if err != nil {
		return llmmodel.ResolvedModel{}, genkitx.ChatModel{}, err
	}
	if !slices.Contains(resolved.Capabilities, llmmodel.CapabilityChat) || !slices.Contains(resolved.Capabilities, llmmodel.CapabilityTools) {
		return llmmodel.ResolvedModel{}, genkitx.ChatModel{}, errors.ErrLLMModelCapabilityMismatch.WithDetails(map[string]any{
			detailRole: string(llmmodel.RoleChatDefault),
		})
	}
	chat, err := s.deps.Registry.Chat(ctx, resolved)
	return resolved, chat, err
}

// Execute runs one claimed run to its end and returns the terminal event the handler writes (the run's end is stored
// first, by the fenced FinishRun). A lost lease returns errors.ErrRunLeaseLost and writes nothing.
func (s *RunServiceImpl) Execute(ctx context.Context, in worker.ExecuteInput) (model.Event, error) {
	ctx, span := s.startRunSpan(ctx, in) // before newRun: the run's own ctx and parent both carry chat.run
	defer span.End()
	return s.newRun(ctx, in).execute()
}
