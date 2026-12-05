package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
)

type RunStatus string

const (
	RunStatusRunning   RunStatus = "running"
	RunStatusCompleted RunStatus = "completed"
	RunStatusFailed    RunStatus = "failed"
	RunStatusCancelled RunStatus = "cancelled"
	// RunStatusAwaitingApproval is a run parked on an `ask` tool: it holds no lease and no worker slot while it waits
	// (M3a R1). RunStatusResumed is a parked run whose decisions were consumed; its continuation carries the chain on.
	RunStatusAwaitingApproval RunStatus = "awaiting_approval"
	RunStatusResumed          RunStatus = "resumed"
)

type StepKind string

const (
	StepKindRouter        StepKind = "router"
	StepKindModel         StepKind = "model"
	StepKindTool          StepKind = "tool"
	StepKindRewrite       StepKind = "rewrite"
	StepKindCitationCheck StepKind = "citation_check"
	StepKindCompaction    StepKind = "compaction"
	StepKindTitle         StepKind = "title"
)

type StepOutcome string

const (
	StepOutcomeSuccess StepOutcome = "success"
	StepOutcomeError   StepOutcome = "error"
	StepOutcomeSkipped StepOutcome = "skipped"
)

type Run struct {
	ID                 uuid.UUID
	ConversationID     uuid.UUID
	AssistantMessageID string
	Status             RunStatus
	Route              string
	ModelRef           string
	ErrorCode          string
	InputTokens        int64
	OutputTokens       int64
	CostUSD            *float64 // the run's LLM spend, from its priced ledger entries (R3); nil when nothing was priced
	DeadlineAt         time.Time
	StartedAt          time.Time
	FinishedAt         *time.Time
	// RequestID is the X-Request-Id of the chat request that began the run (W9).
	RequestID string
	// RequestedModelID is the composer's model for this run (B2-8); nil lets the Agent's override or the role decide.
	RequestedModelID *uuid.UUID
	// Locale is the request's UI language, vi or en (B2-9); it words the run's status labels.
	Locale string
	// ResumedFromRunID is the parked run this one continues (M3a R1); nil for an ordinary run.
	ResumedFromRunID *uuid.UUID
	// QueuedFor is how long the run waited for a worker, measured by the database clock; only ClaimRun fills it.
	QueuedFor time.Duration
}

// SupersededRun is a parked run a new message or a regenerate cut off: the message whose parts must be closed with it.
type SupersededRun struct {
	ID                 uuid.UUID
	AssistantMessageID string
}

// Lease identifies one claim attempt. Token is unique per attempt, so a stale executor's writes are fenced out.
type Lease struct {
	RunID, Token uuid.UUID
	Owner        string
}

// ClaimResult is what a worker learns when it tries to claim a run (amendment W5).
type ClaimResult string

const (
	ClaimResultClaimed            ClaimResult = "claimed"
	ClaimResultHeldElsewhere      ClaimResult = "held_elsewhere"
	ClaimResultExpired            ClaimResult = "expired"
	ClaimResultNotRunning         ClaimResult = "not_running"
	ClaimResultQueuedPastDeadline ClaimResult = "queued_past_deadline"
)

// StreamChatRuns is the outbox topic and Redis Stream that carry chat runs to the worker.
const StreamChatRuns = "chat.runs"

// ChatRunJob is the payload of a chat.runs job. Tenant and request id travel in the outbox columns.
// A run has one owner: UserID (app), VisitorID with WidgetID (widget) or MCPKeyID (mcp), never two.
type ChatRunJob struct {
	RunID          uuid.UUID `json:"runId"`
	ConversationID uuid.UUID `json:"conversationId"`
	UserID         uuid.UUID `json:"userId,omitempty"`
	VisitorID      string    `json:"visitorId,omitempty"`
	WidgetID       uuid.UUID `json:"widgetId,omitempty"`
	MCPKeyID       uuid.UUID `json:"mcpKeyId,omitempty"`
}

// BeginRunInput starts a run in one transaction. Tenant, user and request id come from ctx, never from here.
type BeginRunInput struct {
	ConversationID, AgentID uuid.UUID
	Trigger                 string
	// CreateConversation lets the first submit create its conversation inside BeginRun's transaction.
	CreateConversation bool
	// UserMessage is set for submit-message; RegenerateMessageID for regenerate-message.
	UserMessage         *Message
	RegenerateMessageID string
	AssistantMessageID  string
	Deadline            time.Time
	// RequestedModelID and Locale ride on the run row for the worker (B2-8, B2-9). An empty Locale means LocaleVI.
	RequestedModelID *uuid.UUID
	Locale           string
	// MaxKeyRuns caps the live runs of the calling MCP key, counted under the key's row lock; 0 means no check (every
	// other channel).
	MaxKeyRuns int
}

// BeginContinuationInput resumes a parked run from the owner's decisions in one transaction (M3a R1). Tenant, user and
// request id come from ctx; the assistant message, model and locale are the parked run's own.
type BeginContinuationInput struct {
	ConversationID     uuid.UUID
	AssistantMessageID string
	Decisions          []approvalmodel.Decision
	UserID             uuid.UUID
	Deadline           time.Time
	// Locale is a fallback: the continuation keeps the parked run's locale.
	Locale string
}

// ResumeState is what a continuation's worker reads about the run it continues: the parent's parked state, the
// decisions recorded on its approvals, and the assistant message as the continuation left it at the start.
type ResumeState struct {
	Parked    json.RawMessage
	Approvals []approvalmodel.Approval
	Message   Message
}

// Locales a run row can store (CHECK constraint of migration 20261019000001).
const (
	LocaleVI = "vi"
	LocaleEN = "en"
)

// Triggers the chat endpoint accepts (wire contract).
const (
	TriggerSubmitMessage     = "submit-message"
	TriggerRegenerateMessage = "regenerate-message"
)

// RunSummary is the slice of the latest run that a reopened conversation shows (W7).
type RunSummary struct {
	ID        uuid.UUID
	Status    RunStatus
	ErrorCode string
	RequestID string
	CostUSD   *float64
	// CostHidden is set for a caller without usage.read (RBAC D12): CostUSD is then left empty and the response omits the key.
	CostHidden bool
}

type RunStep struct {
	RunID        uuid.UUID
	Step         int
	Kind         StepKind
	Name         string
	Outcome      StepOutcome
	ErrorCode    string
	InputTokens  int64
	OutputTokens int64
	DurationMS   int64
	StartedAt    time.Time
	Detail       json.RawMessage
}
