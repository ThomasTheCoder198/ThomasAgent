package service

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// RunStore is the part of conversationservice.ChatStore the executor uses (the consumer declares it, rule 2). The
// worker side of the store is fenced by the lease: RecordStep and FinishRun return errors.ErrRunLeaseLost, and write
// nothing, once another executor owns the run.
type RunStore interface {
	// LoadHistory excludes one message by id: a continuation rebuilds its own assistant message from the parked state.
	LoadHistory(ctx context.Context, conversationID uuid.UUID, turns int, excludeMessageID string) (convmodel.History, error)
	// LoadResume is what a continuation reads about the run it continues: parked state, decided approvals and the
	// stored assistant message.
	LoadResume(ctx context.Context, run convmodel.Run) (convmodel.ResumeState, error)
	RecordStep(ctx context.Context, lease convmodel.Lease, step convmodel.RunStep) error
	// FinishRun ends the run; closed are the approvals the run itself cut off, stored already cancelled (R6, Stop).
	FinishRun(ctx context.Context, lease convmodel.Lease, run convmodel.Run, assistant convmodel.Message, closed ...approvalmodel.Approval) error
	// ParkRun ends the run awaiting the owner: the parked state and the pending approvals are stored with the message.
	ParkRun(ctx context.Context, lease convmodel.Lease, run convmodel.Run, assistant convmodel.Message, parked json.RawMessage, approvals []approvalmodel.Approval) error
	// ListMessagesRange pages the messages compaction folds: afterSeq < seq <= throughSeq, oldest first.
	ListMessagesRange(ctx context.Context, conversationID uuid.UUID, afterSeq, throughSeq int64, limit int) ([]convmodel.Message, error)
	SaveSummary(ctx context.Context, conversationID uuid.UUID, summary string, throughSeq int64) error
	SetTitleIfUntitled(ctx context.Context, conversationID uuid.UUID, title string) error
}

// BudgetGuard is what the chat reads from the budget domain (the consumer declares it, rule 2): the daily check
// before a run starts and the run cap the loop enforces. budget BudgetService satisfies it.
type BudgetGuard interface {
	// CheckDaily returns BUDGET_DAILY_EXCEEDED, with its details, once today's spend has reached the effective cap.
	CheckDaily(ctx context.Context) error
	// RunCapUSD is the per-run cost cap in USD.
	RunCapUSD(ctx context.Context) (float64, error)
}

type AgentReader interface {
	Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error)
}

type ModelResolver interface {
	Resolve(ctx context.Context, role llmmodel.Role) (llmmodel.ResolvedModel, error)
	ResolveModel(ctx context.Context, modelID uuid.UUID) (llmmodel.ResolvedModel, error)
}

type ModelRegistry interface {
	Chat(ctx context.Context, m llmmodel.ResolvedModel) (genkitx.ChatModel, error)
	Decision(ctx context.Context, m llmmodel.ResolvedModel) (genkitx.DecisionModel, error)
}

// AttachmentResolver reads the files a run's prompt carries (the consumer declares it, rule 2); attachment
// AttachmentResolver satisfies it. A file that is gone comes back with Expired set, never as an error.
type AttachmentResolver interface {
	ResolveForRun(ctx context.Context, conversationID uuid.UUID, parts []model.FilePart) ([]attachmentmodel.ResolvedAttachment, error)
	// LoadImage reads one image's bytes, bounded by the image limit (a bigger one is ATTACHMENT_FAILED).
	LoadImage(ctx context.Context, conversationID, attachmentID uuid.UUID) ([]byte, error)
}

// VisionDescriber turns an image into text with the vision role (M5 5.3-2); attachment VisionDescriber satisfies it.
type VisionDescriber interface {
	// Describe returns the cached description when there is one, else asks the vision model once and caches it.
	Describe(ctx context.Context, in attachmentmodel.DescribeInput) (string, error)
	// CheckAvailable is nil when a vision model can describe now: the Agent's pin (override) or the role, and one that
	// can see; otherwise ATTACHMENT_VISION_UNAVAILABLE.
	CheckAvailable(ctx context.Context, override *uuid.UUID) error
}

// AttachmentSearcher runs attachment_search for a conversation; ragx.Caller satisfies it.
type AttachmentSearcher interface {
	CallAttachmentSearch(ctx context.Context, conversationID uuid.UUID, input json.RawMessage) (ragx.ToolResult, error)
}

type ToolCaller interface {
	CallTool(ctx context.Context, kbID uuid.UUID, tool ragx.ToolName, input json.RawMessage) (ragx.ToolResult, error)
}

// AppToolSource lists the Custom App tools one Agent offers: enabled for it, in an active version, policy not off. The
// consumer declares it (rule 2); customapp AppService satisfies it.
type AppToolSource interface {
	OfferedTools(ctx context.Context, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error)
}

// ExternalToolSource lists the MCP tools one Agent offers: enabled for it, server live, policy not off, not waiting for
// review and still listed by the server (R6, R18). customapp AppService satisfies it.
type ExternalToolSource interface {
	OfferedExternalTools(ctx context.Context, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error)
}

// ExternalCaller is one run's way to call MCP tools: it opens at most one session per server, on the first call that
// needs it, and Close ends them all. The consumer declares it (rule 2); mcp client RunCaller satisfies it (R7).
type ExternalCaller interface {
	Call(ctx context.Context, tool appmodel.OfferedExternalTool, input json.RawMessage) (mcpx.CallResult, error)
	Close(ctx context.Context) error
}

// ExternalCallerFactory makes the caller of one run. ctx is the run's own context: sessions live as long as the run,
// not as long as the tool batch that happened to open them.
type ExternalCallerFactory interface {
	NewRunCaller(ctx context.Context) ExternalCaller
}

// AppCaller makes one signed call to a Custom App (the consumer declares it, rule 2); customapp client AppClient
// satisfies it. It owns the tool's own timeout and the retries of R12.
type AppCaller interface {
	Call(ctx context.Context, call appclient.AppCall) (appclient.AppResult, error)
}

// ToolAuditor writes the audit row of one tool call (R20); platform audit.Writer satisfies it.
type ToolAuditor interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

type CallLogger interface {
	LLM(ctx context.Context, call calllog.LLMCall)
}
