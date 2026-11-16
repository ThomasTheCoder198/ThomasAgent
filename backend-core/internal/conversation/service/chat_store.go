package service

import (
	"cmp"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	approvalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/repository"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	apprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

const (
	// messagesPerTurn: one user and one assistant message make a turn (ruling A2-15).
	messagesPerTurn = 2
	fieldAgentID    = "agentId"
	fieldMessage    = "message"
	fieldAssistant  = "assistantMessageId"
	fieldLocale     = "locale"
	fieldStatus     = "status"
	// fieldMessageParts is where a continuation that is missing a decision is reported (R3).
	fieldMessageParts = "message.parts"

	// Audit rows a continuation writes (R3, OD-3): the owner's decision and the policy it may change.
	auditActorUser        = "user:"
	auditActionDecided    = "tool.approval.decided"
	auditActionPolicy     = "tool.policy.changed"
	auditTargetApproval   = "approval"
	auditTargetTool       = "tool"
	auditReasonAlways     = "always_allow"
	auditDecisionApproved = "approved"
	auditDecisionDenied   = "denied"

	// Keys of the audit metadata a continuation writes.
	metaApprovalID = "approvalId"
	metaToolID     = "toolId"
	metaFrom       = "from"
	metaTo         = "to"
	metaReason     = "reason"
	metaDecision   = "decision"
	metaAlways     = "always"

	logApprovalDecided = "tool approval decided"

	// auditSourceApp and auditSourceMCP mark the audit row of a parked call that never ran (R20): App and MCP tools park.
	auditSourceApp = approvalmodel.AuditSourceApp
	auditSourceMCP = approvalmodel.AuditSourceMCP

	// auditSourceComposio marks the row of a Composio call; composioToolNamePrefix starts every Composio meta tool name
	// (R3: they keep Composio's own names).
	auditSourceComposio    = approvalmodel.AuditSourceComposio
	composioToolNamePrefix = "COMPOSIO_"

	fieldDecision = "decision"
	// mcpToolNamePrefix starts the model-visible name of an MCP tool (mcpmodel.ModelToolName).
	mcpToolNamePrefix = "mcp_"
)

// ChatStore is the persistence port of the M2 run (amendment W; the index interface, updated). Every method scopes by
// the tenant in ctx, and by the authenticated user where it names a conversation; writers of one conversation are
// serialized by its row lock. BeginRun is the API side; ClaimRun to FailRun are the worker side, fenced by the lease.
type ChatStore interface {
	EnsureConversation(ctx context.Context, id, agentID uuid.UUID, userID uuid.UUID) (model.Conversation, bool, error)
	// LoadHistory reads the latest turns of the conversation; excludeMessageID leaves one message out (a continuation
	// rebuilds its own assistant message from the parked state).
	LoadHistory(ctx context.Context, conversationID uuid.UUID, turns int, excludeMessageID string) (model.History, error)
	// BeginRun optionally creates the conversation, applies the message mutation, inserts the run and enqueues its chat.runs job in one transaction.
	BeginRun(ctx context.Context, in model.BeginRunInput) (model.Run, string, error)
	// ParkedRun is the read-only pre-check of a continuation: the run that waits for approval on the assistant message and
	// the conversation it belongs to, both tenant and user scoped. A run that is not parked is TOOL_APPROVAL_CLOSED.
	ParkedRun(ctx context.Context, conversationID uuid.UUID, assistantMessageID string) (model.Run, model.Conversation, error)
	// BeginContinuation consumes the owner's decisions and begins the continuation run with its job, in one transaction.
	BeginContinuation(ctx context.Context, in model.BeginContinuationInput) (model.Run, string, error)
	// LoadResume is what the worker of a continuation reads about the run it continues.
	LoadResume(ctx context.Context, run model.Run) (model.ResumeState, error)
	ClaimRun(ctx context.Context, runID uuid.UUID, owner string, lease time.Duration) (model.Run, model.Lease, model.ClaimResult, error)
	RenewLease(ctx context.Context, lease model.Lease, d time.Duration) error
	RecordStep(ctx context.Context, lease model.Lease, step model.RunStep) error
	// FinishRun ends the run. closed are approvals the run itself cut off (a cap or a Stop before it could park): they are
	// stored already cancelled, so the audit trail of a call that never ran still exists.
	FinishRun(ctx context.Context, lease model.Lease, run model.Run, assistant model.Message, closed ...approvalmodel.Approval) error
	// ParkRun ends the run awaiting the owner's approval of its `ask` calls (M3a R1): the same fenced write as FinishRun,
	// with the run's parked state and the pending approvals stored in the one transaction.
	ParkRun(ctx context.Context, lease model.Lease, run model.Run, assistant model.Message, parked json.RawMessage, approvals []approvalmodel.Approval) error
	FailRun(ctx context.Context, runID uuid.UUID, code string, onlyIfExpired bool) (bool, error)
	RunStatus(ctx context.Context, runID uuid.UUID) (model.Run, error)
	SaveSummary(ctx context.Context, conversationID uuid.UUID, summary string, throughSeq int64) error
	ListMessagesRange(ctx context.Context, conversationID uuid.UUID, afterSeq, throughSeq int64, limit int) ([]model.Message, error)
	// SetTitleIfUntitled names a conversation that has no title; one the user already named is left alone.
	SetTitleIfUntitled(ctx context.Context, conversationID uuid.UUID, title string) error
	ActiveRun(ctx context.Context, runID uuid.UUID) (model.Run, error)
	// CancelParkedRun is Stop for a run parked on an approval: no worker listens to it, so the store ends it directly (R5).
	// A run that is no longer awaiting approval is RUN_NOT_ACTIVE. ctx carries the tenant and the conversation owner.
	CancelParkedRun(ctx context.Context, runID uuid.UUID) (model.Run, error)
	// ExpireParkedRun is the sweep's close of one run whose approvals are due (R4); it returns how many approvals it
	// expired, 0 when a consume, a Stop or a new message got there first. ctx carries the run's tenant AND its
	// conversation owner, because the conversation lock is user-scoped.
	ExpireParkedRun(ctx context.Context, conversationID, runID uuid.UUID) (int, error)
}

type ChatStoreImpl struct {
	pool          *pgxpool.Pool
	conversations repository.ConversationRepo
	messages      repository.MessageRepo
	runs          repository.RunRepo
	agents        agentrepository.AgentRepo
	approvals     approvalrepository.ApprovalRepo
	tools         apprepository.ToolRepo
	finishTimeout time.Duration
	log           *slog.Logger
}

// NewChatStore wires the store. log may be nil: the store then logs nothing.
func NewChatStore(pool *pgxpool.Pool, conversations repository.ConversationRepo, messages repository.MessageRepo,
	runs repository.RunRepo, agents agentrepository.AgentRepo, approvals approvalrepository.ApprovalRepo, tools apprepository.ToolRepo,
	finishTimeout time.Duration, log *slog.Logger) ChatStore {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &ChatStoreImpl{pool: pool, conversations: conversations, messages: messages, runs: runs, agents: agents, approvals: approvals,
		tools: tools, finishTimeout: finishTimeout, log: log}
}

// EnsureConversation follows ruling A2-14.
func (s *ChatStoreImpl) EnsureConversation(ctx context.Context, id, agentID uuid.UUID, userID uuid.UUID) (model.Conversation, bool, error) {
	if err := checkConversationUser(ctx, userID); err != nil {
		return model.Conversation{}, false, err
	}
	existing, err := s.conversations.GetConversation(ctx, s.pool, id)
	if err == nil {
		if err := checkConversationAgent(existing, agentID); err != nil {
			return model.Conversation{}, false, err
		}
		return existing, false, nil
	}
	if errors.CodeOf(err) != errors.CodeConversationNotFound {
		return model.Conversation{}, false, errors.Normalize(err)
	}
	if isPublicCaller(ctx) {
		// A visitor or a key never creates a conversation under an id they chose: another owner's id looks exactly like a free one.
		return model.Conversation{}, false, errors.ErrConversationNotFound
	}
	if agentID == uuid.Nil {
		return model.Conversation{}, false, errors.FieldError(fieldAgentID, errors.FieldCodeRequired)
	}
	if _, err := s.agents.GetAgent(ctx, s.pool, agentID); err != nil {
		return model.Conversation{}, false, errors.Normalize(err)
	}
	created, err := s.conversations.InsertConversation(ctx, s.pool, model.Conversation{ID: id, AgentID: agentID, UserID: userID})
	if postgres.IsUniqueViolation(err) {
		return s.existingAfterConflict(ctx, id, agentID)
	}
	if err != nil {
		return model.Conversation{}, false, errors.Normalize(err)
	}
	return created, true, nil
}

// isPublicCaller: the owner in ctx is a widget visitor or an MCP key, not a signed-in user.
func isPublicCaller(ctx context.Context) bool {
	_, visitor := visitorctx.From(ctx)
	_, key := mcpcaller.From(ctx)
	return visitor || key
}

func (s *ChatStoreImpl) existingAfterConflict(ctx context.Context, id, agentID uuid.UUID) (model.Conversation, bool, error) {
	// A concurrent create may win in this org and user; any other owner remains not found.
	existing, err := s.conversations.GetConversation(ctx, s.pool, id)
	if err != nil {
		return model.Conversation{}, false, errors.Normalize(err)
	}
	if err := checkConversationAgent(existing, agentID); err != nil {
		return model.Conversation{}, false, err
	}
	return existing, false, nil
}

func checkConversationUser(ctx context.Context, userID uuid.UUID) error {
	if _, ok := visitorctx.From(ctx); ok {
		return nil // the visitor is the owner; the repository scopes every read to them
	}
	if _, ok := mcpcaller.From(ctx); ok {
		return nil // so is the key
	}
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok || user.ID == uuid.Nil {
		return errors.ErrUnauthenticated
	}
	if userID != user.ID {
		return errors.ErrConversationNotFound
	}
	return nil
}

func checkConversationAgent(existing model.Conversation, agentID uuid.UUID) error {
	if agentID != uuid.Nil && agentID != existing.AgentID {
		return errors.FieldError(fieldAgentID, errors.FieldCodeInvalid)
	}
	return nil
}

func (s *ChatStoreImpl) LoadHistory(ctx context.Context, conversationID uuid.UUID, turns int, excludeMessageID string) (model.History, error) {
	conversation, err := s.conversations.GetConversation(ctx, s.pool, conversationID)
	if err != nil {
		return model.History{}, errors.Normalize(err)
	}
	latest, err := s.messages.ListLatestExcept(ctx, s.pool, conversationID, turns*messagesPerTurn, excludeMessageID)
	if err != nil {
		return model.History{}, errors.Normalize(err)
	}
	kept := make([]model.Message, 0, len(latest))
	for _, m := range latest {
		if m.Seq > conversation.SummaryThroughSeq {
			kept = append(kept, m)
		}
	}
	peak, err := s.runs.PeakInputTokens(ctx, s.pool, conversationID)
	if err != nil {
		return model.History{}, errors.Normalize(err)
	}
	return model.History{Conversation: conversation, Messages: kept, PeakInputTokens: peak}, nil
}

// BeginRun is the only way to start a run, so no run exists without its job. It expires this conversation's dead
// runs first, so a crashed replica never locks it (R6). The request id of the call is the run's id everywhere (W9).
func (s *ChatStoreImpl) BeginRun(ctx context.Context, in model.BeginRunInput) (model.Run, string, error) {
	if err := validateBeginRun(in); err != nil {
		return model.Run{}, "", err
	}
	caller, err := callerOf(ctx)
	if err != nil {
		return model.Run{}, "", err
	}
	// The outbox row and the run row must agree, so a missing id is settled here rather than in each of them.
	if !requestid.IsValid(requestid.FromContext(ctx)) {
		ctx = requestid.NewContext(ctx, requestid.NewJob())
	}
	run := model.Run{ID: uuid.New(), ConversationID: in.ConversationID, AssistantMessageID: in.AssistantMessageID,
		Status: model.RunStatusRunning, DeadlineAt: in.Deadline, RequestID: requestid.FromContext(ctx),
		RequestedModelID: in.RequestedModelID, Locale: cmp.Or(in.Locale, model.LocaleVI)}
	var outboxID string
	err = postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		outboxID, err = s.writeBeginRun(ctx, tx, in, run, caller)
		return err
	})
	if err != nil {
		return model.Run{}, "", err
	}
	return run, outboxID, nil
}

func (s *ChatStoreImpl) writeBeginRun(ctx context.Context, tx pgx.Tx, in model.BeginRunInput, run model.Run, caller runCaller) (string, error) {
	if err := s.checkVisitorIdle(ctx, tx, caller); err != nil {
		return "", err
	}
	if err := s.checkKeyCapacity(ctx, tx, caller, in.MaxKeyRuns); err != nil {
		return "", err
	}
	conversation, err := s.conversationForBegin(ctx, tx, in, caller.userID)
	if err != nil {
		return "", err
	}
	if err := checkConversationAgent(conversation, in.AgentID); err != nil {
		return "", err
	}
	if _, err := s.runs.ExpireStale(ctx, tx, in.ConversationID, s.finishTimeout); err != nil {
		return "", err
	}
	// R5: a parked run is superseded before the message mutation, so its parts are closed while the row exists (a
	// regenerate then replaces that row) and no write ever targets a deleted message.
	if err := s.supersedeParked(ctx, tx, conversation); err != nil {
		return "", err
	}
	if err := s.mutateMessages(ctx, tx, in); err != nil {
		return "", err
	}
	if err := s.runs.InsertRun(ctx, tx, run); err != nil {
		return "", err
	}
	return jobs.EnqueueOutbox(ctx, tx, model.StreamChatRuns, caller.job(run.ID, in.ConversationID))
}

// runCaller is who starts a run: a signed-in user, a widget visitor or an MCP key (exactly one).
type runCaller struct {
	userID  uuid.UUID
	visitor visitorctx.Visitor
	keyID   uuid.UUID
}

func callerOf(ctx context.Context) (runCaller, error) {
	if caller, ok := mcpcaller.From(ctx); ok {
		return runCaller{keyID: caller.KeyID}, nil
	}
	if visitor, ok := visitorctx.From(ctx); ok {
		return runCaller{visitor: visitor}, nil
	}
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok || user.ID == uuid.Nil {
		return runCaller{}, errors.ErrConversationNotFound
	}
	return runCaller{userID: user.ID}, nil
}

func (c runCaller) job(runID, conversationID uuid.UUID) model.ChatRunJob {
	return model.ChatRunJob{RunID: runID, ConversationID: conversationID, UserID: c.userID, VisitorID: c.visitor.ID, WidgetID: c.visitor.WidgetID, MCPKeyID: c.keyID}
}

// checkVisitorIdle is R8's one running run per visitor. It takes the visitor's row lock first, so the conversation lock
// that follows keeps the visitor-then-conversation order of the erase and two concurrent messages cannot both pass.
func (s *ChatStoreImpl) checkVisitorIdle(ctx context.Context, tx pgx.Tx, caller runCaller) error {
	if caller.visitor.ID == "" {
		return nil
	}
	live, err := s.runs.CountVisitorRuns(ctx, tx, caller.visitor.ID)
	if err != nil {
		return err
	}
	if live > 0 {
		return errors.ErrVisitorRunInProgress
	}
	return nil
}

// checkKeyCapacity is the exact count of an MCP key's live runs (spec §9b). The key's row lock comes first, in the same
// place as the visitor's, so the conversation lock that follows keeps the key-then-conversation order. maxRuns 0 skips
// the check, as does any caller that is not a key.
func (s *ChatStoreImpl) checkKeyCapacity(ctx context.Context, tx pgx.Tx, caller runCaller, maxRuns int) error {
	if caller.keyID == uuid.Nil || maxRuns < 1 {
		return nil
	}
	live, err := s.runs.CountKeyRuns(ctx, tx, caller.keyID)
	if err != nil {
		return err
	}
	if live >= maxRuns {
		return errors.ErrMCPKeyRunLimit
	}
	return nil
}

func (s *ChatStoreImpl) conversationForBegin(ctx context.Context, tx pgx.Tx, in model.BeginRunInput, userID uuid.UUID) (model.Conversation, error) {
	conversation, err := s.conversations.GetConversationForUpdate(ctx, tx, in.ConversationID)
	if err == nil || !in.CreateConversation || !stderrors.Is(err, errors.ErrConversationNotFound) {
		return conversation, err
	}
	if in.AgentID == uuid.Nil {
		return model.Conversation{}, errors.FieldError(fieldAgentID, errors.FieldCodeRequired)
	}
	if _, err := s.agents.GetAgent(ctx, tx, in.AgentID); err != nil {
		return model.Conversation{}, errors.Normalize(err)
	}
	created, err := s.conversations.InsertConversationIfAbsent(ctx, tx, model.Conversation{
		ID: in.ConversationID, AgentID: in.AgentID, UserID: userID,
	})
	if err != nil {
		return model.Conversation{}, errors.Normalize(err)
	}
	if created {
		return s.conversations.GetConversationForUpdate(ctx, tx, in.ConversationID)
	}
	// A concurrent creator committed first. The new snapshot may see it only for this tenant and user.
	return s.conversations.GetConversationForUpdate(ctx, tx, in.ConversationID)
}

func validateBeginRun(in model.BeginRunInput) error {
	if in.CreateConversation && in.RegenerateMessageID != "" {
		return errors.FieldError(fieldMessage, errors.FieldCodeInvalid)
	}
	if in.UserMessage == nil && in.RegenerateMessageID == "" {
		return errors.FieldError(fieldMessage, errors.FieldCodeRequired)
	}
	if in.AssistantMessageID == "" {
		return errors.FieldError(fieldAssistant, errors.FieldCodeRequired)
	}
	if in.Locale != "" && in.Locale != model.LocaleVI && in.Locale != model.LocaleEN {
		return errors.FieldError(fieldLocale, errors.FieldCodeInvalid)
	}
	return nil
}

// mutateMessages applies the message half of BeginRun. Regenerate takes the last assistant message (dropped, R6) or
// the last user message when no answer was saved (kept, W7); any other id is NOT_FOUND.
func (s *ChatStoreImpl) mutateMessages(ctx context.Context, tx pgx.Tx, in model.BeginRunInput) error {
	if in.UserMessage != nil {
		msg := *in.UserMessage
		msg.Role = model.RoleUser
		if err := s.messages.InsertMessage(ctx, tx, in.ConversationID, msg); err != nil {
			return err
		}
		return s.conversations.Touch(ctx, tx, in.ConversationID)
	}
	last, ok, err := s.messages.Last(ctx, tx, in.ConversationID)
	if err != nil {
		return err
	}
	if !ok || last.ID != in.RegenerateMessageID {
		return errors.ErrNotFound
	}
	if last.Role == model.RoleAssistant {
		return s.messages.DeleteMessage(ctx, tx, in.ConversationID, last.ID)
	}
	return nil
}

// supersedeParked cancels the conversation's parked run, if it has one, because a new message or a regenerate arrived
// (R5): its pending approvals become superseded, its stored parts close, and each closed approval is audited.
func (s *ChatStoreImpl) supersedeParked(ctx context.Context, tx pgx.Tx, conversation model.Conversation) error {
	parked, err := s.runs.SupersedeParked(ctx, tx, conversation.ID)
	if err != nil {
		return err
	}
	for _, run := range parked {
		closed, err := s.approvals.CloseAll(ctx, tx, run.ID, approvalmodel.StatusSuperseded)
		if err != nil {
			return err
		}
		if err := s.closeParts(ctx, tx, conversation, run.ID, run.AssistantMessageID, model.CloseReasonSuperseded, closed); err != nil {
			return err
		}
	}
	return nil
}

// CancelParkedRun locks the conversation, then the run (it must still be awaiting approval), then closes the approvals,
// the run and the message parts, in that order (R5). The run is read tenant- and user-scoped first, so a run the caller
// cannot see is NOT_FOUND like on every other run route.
func (s *ChatStoreImpl) CancelParkedRun(ctx context.Context, runID uuid.UUID) (model.Run, error) {
	row, err := s.RunStatus(ctx, runID)
	if err != nil {
		return model.Run{}, err
	}
	var cancelled model.Run
	err = s.locked(ctx, row.ConversationID, func(tx pgx.Tx, conversation model.Conversation) error {
		parked, found, err := s.runs.LockParkedRun(ctx, tx, row.ConversationID, runID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrRunNotActive
		}
		closed, err := s.approvals.CloseAll(ctx, tx, runID, approvalmodel.StatusCancelled)
		if err != nil {
			return err
		}
		if err := s.runs.CancelParked(ctx, tx, runID, ""); err != nil {
			return err
		}
		if err := s.closeParts(ctx, tx, conversation, runID, parked.AssistantMessageID, model.CloseReasonStopped, closed); err != nil {
			return err
		}
		cancelled = parked
		cancelled.Status, cancelled.ErrorCode = model.RunStatusCancelled, ""
		return nil
	})
	if err != nil {
		return model.Run{}, errors.Normalize(err)
	}
	return cancelled, nil
}

// ExpireParkedRun is the sweep's close of one run (R4, C1). The run is locked first and the approvals are expired only
// where their time is up, so a decision committed after the sweep's read is never overwritten: a run that is no longer
// parked, or whose approvals are no longer due, changes nothing and answers 0. Parts and audit follow the rows that
// actually changed.
func (s *ChatStoreImpl) ExpireParkedRun(ctx context.Context, conversationID, runID uuid.UUID) (int, error) {
	expired := 0
	err := s.locked(ctx, conversationID, func(tx pgx.Tx, conversation model.Conversation) error {
		parked, found, err := s.runs.LockParkedRun(ctx, tx, conversationID, runID)
		if err != nil || !found {
			return err
		}
		closed, err := s.approvals.ExpireForRun(ctx, tx, runID)
		if err != nil || len(closed) == 0 {
			return err
		}
		if err := s.runs.CancelParked(ctx, tx, runID, string(errors.CodeToolApprovalExpired)); err != nil {
			return err
		}
		if err := s.closeParts(ctx, tx, conversation, runID, parked.AssistantMessageID, model.CloseReasonExpired, closed); err != nil {
			return err
		}
		expired = len(closed)
		return nil
	})
	if err != nil {
		return 0, errors.Normalize(err)
	}
	return expired, nil
}

// closeParts is the one close shared by Stop, supersede and expiry: it rewrites the parked message's waiting parts and
// writes one audit row per approval the caller actually closed (R20). The message update must change exactly one row,
// so a close placed after the message was deleted fails loudly and rolls the whole transaction back.
func (s *ChatStoreImpl) closeParts(ctx context.Context, tx pgx.Tx, conversation model.Conversation, runID uuid.UUID, assistantMessageID, reason string, closed []approvalmodel.Approval) error {
	message, err := s.messages.Get(ctx, tx, conversation.ID, assistantMessageID)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	parts, err := model.CloseApprovalParts(message.Parts, reason)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	message.Parts = parts
	if err := s.messages.UpdateMessage(ctx, tx, conversation.ID, message); err != nil {
		return err
	}
	for _, approval := range closed {
		if err := s.auditClosed(ctx, tx, conversation, runID, approval); err != nil {
			return err
		}
	}
	return nil
}

// auditClosed is the tool.call row of a call that was parked and never ran: its status is the approval's final status
// (cancelled, expired or superseded). It carries ids and the input hash, never the input. Like the rows the run
// writes, it names the App, its version, the channel and the manifest tool name, so the Tools page's history (filtered
// by App) shows it; an MCP tool names its server instead. A tool whose App or server is gone since keeps the
// model-visible name and no id.
func (s *ChatStoreImpl) auditClosed(ctx context.Context, tx pgx.Tx, conversation model.Conversation, runID uuid.UUID, approval approvalmodel.Approval) error {
	meta := map[string]any{
		approvalmodel.AuditMetaStatus: string(approval.Status), approvalmodel.AuditMetaSource: auditSourceFor(approval.ToolName),
		approvalmodel.AuditMetaTool: approval.ToolName, approvalmodel.AuditMetaApprovalID: approval.ID,
		approvalmodel.AuditMetaRunID: runID.String(), approvalmodel.AuditMetaToolCallID: approval.ToolCallID,
		approvalmodel.AuditMetaInputSHA256: approval.InputSHA256,
		approvalmodel.AuditMetaChannel:     cmp.Or(conversation.Channel, model.ChannelApp),
	}
	if conversation.VisitorID != "" {
		meta[approvalmodel.AuditMetaVisitorHash] = visitorctx.Hash(conversation.VisitorID)
	}
	if err := s.addToolSourceMeta(ctx, tx, approval, meta); err != nil {
		return err
	}
	if approval.Status == approvalmodel.StatusExpired {
		meta[approvalmodel.AuditMetaErrorCode] = string(errors.CodeToolApprovalExpired)
	}
	return audit.Record(ctx, tx, audit.Event{Actor: approvalmodel.AuditActorAgentPrefix + conversation.AgentID.String(),
		Action: approvalmodel.AuditActionToolCall, TargetType: approvalmodel.AuditTargetTool, TargetID: approval.ToolName, Metadata: meta})
}

// auditSourceFor is the source of a call whose tool row may be gone: the model-visible name tells an MCP tool from an
// App tool.
func auditSourceFor(modelName string) string {
	switch {
	case strings.HasPrefix(modelName, mcpToolNamePrefix):
		return auditSourceMCP
	case strings.HasPrefix(modelName, composioToolNamePrefix):
		return auditSourceComposio
	}
	return auditSourceApp
}

// addToolSourceMeta adds the live source of a tool to an audit row: an App's id and version, or an MCP server's id and
// slug, and the tool's own name; without a tool row or a live source it leaves meta as it is.
func (s *ChatStoreImpl) addToolSourceMeta(ctx context.Context, tx pgx.Tx, approval approvalmodel.Approval, meta map[string]any) error {
	if approval.ToolID == nil {
		return nil
	}
	ref, found, err := s.tools.SourceOfTool(ctx, tx, *approval.ToolID)
	if err != nil || !found {
		return err
	}
	meta[approvalmodel.AuditMetaTool] = ref.ToolName
	if ref.Kind == appmodel.SourceKindComposio {
		meta[approvalmodel.AuditMetaSource] = auditSourceComposio
		if len(ref.Toolkits) > 0 {
			meta[approvalmodel.AuditMetaToolkits] = ref.Toolkits
		}
		return nil
	}
	if ref.Kind == appmodel.SourceKindMCP {
		meta[approvalmodel.AuditMetaSource] = auditSourceMCP
		meta[approvalmodel.AuditMetaServerID] = ref.ServerID.String()
		meta[approvalmodel.AuditMetaServerSlug] = ref.ServerSlug
		return nil
	}
	meta[approvalmodel.AuditMetaAppID] = ref.AppID.String()
	if ref.AppVersion != "" {
		meta[approvalmodel.AuditMetaAppVersion] = ref.AppVersion
	}
	return nil
}

// ClaimRun makes one executor of a run. A refused claim is explained by one read (amendment W5): the caller acks and
// drops it, or marks the run interrupted or past its deadline.
func (s *ChatStoreImpl) ClaimRun(ctx context.Context, runID uuid.UUID, owner string, lease time.Duration) (model.Run, model.Lease, model.ClaimResult, error) {
	attempt := model.Lease{RunID: runID, Token: uuid.New(), Owner: owner}
	run, claimed, err := s.runs.ClaimRun(ctx, s.pool, runID, attempt, lease)
	if err != nil {
		return model.Run{}, model.Lease{}, "", errors.Normalize(err)
	}
	if claimed {
		return run, attempt, model.ClaimResultClaimed, nil
	}
	state, err := s.runs.ClaimState(ctx, s.pool, runID)
	if err != nil {
		return model.Run{}, model.Lease{}, "", errors.Normalize(err)
	}
	// The refused run carries what the caller needs to finish the story (its id and deadline for the stream expiry).
	return model.Run{ID: runID, Status: state.Status, DeadlineAt: state.DeadlineAt}, model.Lease{}, classifyRefusedClaim(state), nil
}

func classifyRefusedClaim(state repository.ClaimState) model.ClaimResult {
	switch {
	case !state.Found || state.Status != model.RunStatusRunning:
		return model.ClaimResultNotRunning
	case !state.LeaseHeld && state.PastDeadline:
		return model.ClaimResultQueuedPastDeadline
	case state.LeaseHeld && state.LeaseLapsed:
		return model.ClaimResultExpired
	default:
		return model.ClaimResultHeldElsewhere
	}
}

func (s *ChatStoreImpl) RenewLease(ctx context.Context, lease model.Lease, d time.Duration) error {
	renewed, err := s.runs.RenewLease(ctx, s.pool, lease, d)
	if err != nil {
		return errors.Normalize(err)
	}
	if !renewed {
		return errors.ErrRunLeaseLost
	}
	return nil
}

// RecordStep writes only while the lease is live; the statement holds the run row, so it never races the expiry.
func (s *ChatStoreImpl) RecordStep(ctx context.Context, lease model.Lease, step model.RunStep) error {
	written, err := s.runs.InsertFencedStep(ctx, s.pool, lease, step)
	if err != nil {
		return errors.Normalize(err)
	}
	if !written {
		return errors.ErrRunLeaseLost
	}
	return nil
}

// FinishRun locks the conversation first (for seq), then the fenced run update is the first run statement: a lost
// lease rolls the whole transaction back and nothing is stored. A continuation writes into the message it continues and
// clears its parent's parked state in the same transaction (R1, I6).
func (s *ChatStoreImpl) FinishRun(ctx context.Context, lease model.Lease, run model.Run, assistant model.Message, closed ...approvalmodel.Approval) error {
	if run.Status == model.RunStatusRunning || run.Status == model.RunStatusAwaitingApproval {
		return errors.FieldError(fieldStatus, errors.FieldCodeInvalid)
	}
	return s.locked(ctx, run.ConversationID, func(tx pgx.Tx, _ model.Conversation) error {
		finished, err := s.runs.FinishFencedRun(ctx, tx, lease, run)
		if err != nil {
			return err
		}
		if !finished {
			return errors.ErrRunLeaseLost
		}
		if err := s.endContinuation(ctx, tx, run, assistant); err != nil {
			return err
		}
		if err := s.approvals.InsertAll(ctx, tx, closed); err != nil {
			return err
		}
		return s.conversations.Touch(ctx, tx, run.ConversationID)
	})
}

// ParkRun is FinishRun for a run that waits for the owner: the conversation row first (for seq), then the fenced run
// update, so a lost lease rolls everything back and nothing is stored.
func (s *ChatStoreImpl) ParkRun(ctx context.Context, lease model.Lease, run model.Run, assistant model.Message, parked json.RawMessage, approvals []approvalmodel.Approval) error {
	if len(approvals) == 0 || len(parked) == 0 {
		return errors.FieldError(fieldStatus, errors.FieldCodeInvalid)
	}
	return s.locked(ctx, run.ConversationID, func(tx pgx.Tx, _ model.Conversation) error {
		ok, err := s.runs.ParkFencedRun(ctx, tx, lease, run, parked)
		if err != nil {
			return err
		}
		if !ok {
			return errors.ErrRunLeaseLost
		}
		if err := s.endContinuation(ctx, tx, run, assistant); err != nil {
			return err
		}
		if err := s.approvals.InsertAll(ctx, tx, approvals); err != nil {
			return err
		}
		return s.conversations.Touch(ctx, tx, run.ConversationID)
	})
}

// endContinuation stores a run's message after its fenced end. An ordinary run inserts it; a continuation updates the
// message it continues (an update must change exactly one row) and clears its parent's parked state, even when it has
// no message to write (the close-only path), so the parent never keeps parked output once its chain ended.
func (s *ChatStoreImpl) endContinuation(ctx context.Context, tx pgx.Tx, run model.Run, assistant model.Message) error {
	if run.ResumedFromRunID == nil {
		return s.storeAssistant(ctx, tx, run.ConversationID, assistant)
	}
	if err := s.runs.ClearParkedState(ctx, tx, *run.ResumedFromRunID); err != nil {
		return err
	}
	if len(assistant.Parts) == 0 {
		return nil
	}
	assistant.Role = model.RoleAssistant
	return s.messages.UpdateMessage(ctx, tx, run.ConversationID, assistant)
}

func (s *ChatStoreImpl) storeAssistant(ctx context.Context, tx pgx.Tx, conversationID uuid.UUID, assistant model.Message) error {
	if len(assistant.Parts) == 0 {
		return nil
	}
	assistant.Role = model.RoleAssistant
	return s.messages.InsertMessage(ctx, tx, conversationID, assistant)
}

// ParkedRun is the read-only half of a continuation's pre-checks (the daily and model checks run between it and
// BeginContinuation). The conversation read is tenant and user scoped: a conversation that is not the caller's is
// CONVERSATION_NOT_FOUND, one without a run waiting on that message is TOOL_APPROVAL_CLOSED.
func (s *ChatStoreImpl) ParkedRun(ctx context.Context, conversationID uuid.UUID, assistantMessageID string) (model.Run, model.Conversation, error) {
	conversation, err := s.conversations.GetConversation(ctx, s.pool, conversationID)
	if err != nil {
		return model.Run{}, model.Conversation{}, errors.Normalize(err)
	}
	run, found, err := s.runs.FindParkedRun(ctx, s.pool, conversationID, assistantMessageID, false)
	if err != nil {
		return model.Run{}, model.Conversation{}, errors.Normalize(err)
	}
	if !found {
		return model.Run{}, model.Conversation{}, errors.ErrToolApprovalClosed
	}
	return run, conversation, nil
}

// BeginContinuation consumes the owner's decisions and begins the continuation run in one transaction, in the lock
// order conversation, run, approvals, tools (R3). It calls repositories only; the chat service has already run the daily
// and model checks, so a refusal there left every approval pending.
func (s *ChatStoreImpl) BeginContinuation(ctx context.Context, in model.BeginContinuationInput) (model.Run, string, error) {
	if in.AssistantMessageID == "" {
		return model.Run{}, "", errors.FieldError(fieldAssistant, errors.FieldCodeRequired)
	}
	if len(in.Decisions) == 0 {
		return model.Run{}, "", errors.FieldError(fieldMessageParts, errors.FieldCodeRequired)
	}
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok || user.ID == uuid.Nil || (in.UserID != uuid.Nil && in.UserID != user.ID) {
		return model.Run{}, "", errors.ErrConversationNotFound
	}
	if !requestid.IsValid(requestid.FromContext(ctx)) {
		ctx = requestid.NewContext(ctx, requestid.NewJob())
	}
	var run model.Run
	var outboxID string
	err := s.locked(ctx, in.ConversationID, func(tx pgx.Tx, _ model.Conversation) error {
		var err error
		run, outboxID, err = s.writeContinuation(ctx, tx, in, user.ID)
		return err
	})
	if err != nil {
		return model.Run{}, "", err
	}
	return run, outboxID, nil
}

func (s *ChatStoreImpl) writeContinuation(ctx context.Context, tx pgx.Tx, in model.BeginContinuationInput, userID uuid.UUID) (model.Run, string, error) {
	parked, found, err := s.runs.FindParkedRun(ctx, tx, in.ConversationID, in.AssistantMessageID, true)
	if err != nil {
		return model.Run{}, "", err
	}
	if !found { // the conversation is the caller's (locked proved it): the run is simply not waiting any more
		return model.Run{}, "", errors.ErrToolApprovalClosed
	}
	consumed, err := s.consumeDecisions(ctx, tx, parked, in, userID)
	if err != nil {
		return model.Run{}, "", err
	}
	run := model.Run{ID: uuid.New(), ConversationID: in.ConversationID, AssistantMessageID: parked.AssistantMessageID,
		Status: model.RunStatusRunning, DeadlineAt: in.Deadline, RequestID: requestid.FromContext(ctx),
		RequestedModelID: parked.RequestedModelID, Locale: cmp.Or(parked.Locale, in.Locale, model.LocaleVI), ResumedFromRunID: &parked.ID}
	if err := s.runs.InsertRun(ctx, tx, run); err != nil {
		return model.Run{}, "", err
	}
	outboxID, err := jobs.EnqueueOutbox(ctx, tx, model.StreamChatRuns, model.ChatRunJob{RunID: run.ID, ConversationID: in.ConversationID, UserID: userID})
	if err != nil {
		return model.Run{}, "", err
	}
	if err := s.auditDecisions(ctx, tx, consumed, userID); err != nil {
		return model.Run{}, "", err
	}
	return run, outboxID, nil
}

// consumeDecisions is steps 2 to 5 of a continuation (R3): check the decisions against the run's approvals, consume
// them, apply "always allow", rewrite the stored parts and mark the parked run resumed. It returns the consumed rows.
func (s *ChatStoreImpl) consumeDecisions(ctx context.Context, tx pgx.Tx, parked model.Run, in model.BeginContinuationInput, userID uuid.UUID) ([]approvalmodel.Approval, error) {
	rows, err := s.approvals.ForRun(ctx, tx, parked.ID)
	if err != nil {
		return nil, err
	}
	if err := checkDecisions(rows, in.Decisions); err != nil {
		return nil, err
	}
	consumed, err := s.approvals.ConsumeAll(ctx, tx, parked.ID, in.Decisions, userID)
	if err != nil {
		return nil, err
	}
	if len(consumed) != len(in.Decisions) { // a second tab, an expired or a closed approval: nothing is decided (R3)
		return nil, errors.ErrToolApprovalClosed
	}
	if err := s.applyAlwaysAllow(ctx, tx, consumed, userID); err != nil {
		return nil, err
	}
	if err := s.respondStoredParts(ctx, tx, parked, in.Decisions); err != nil {
		return nil, err
	}
	if err := s.runs.MarkResumed(ctx, tx, parked.ID); err != nil {
		return nil, err
	}
	return consumed, nil
}

// checkDecisions pins the request to the run's own approvals (R3): every decision names an approval of the run with the
// tool call it was issued for (else TOOL_APPROVAL_NOT_FOUND, never a hint of another run's ids), appears once, and every
// pending approval has its decision (else APPROVAL_MISSING: a missing decision is never a deny).
func checkDecisions(rows []approvalmodel.Approval, decisions []approvalmodel.Decision) error {
	byID := make(map[string]approvalmodel.Approval, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	decided := make(map[string]struct{}, len(decisions))
	for _, d := range decisions {
		row, known := byID[d.ApprovalID]
		if !known || row.ToolCallID != d.ToolCallID {
			return errors.ErrToolApprovalNotFound
		}
		if _, repeated := decided[d.ApprovalID]; repeated {
			return errors.FieldError(fieldMessageParts, errors.FieldCodeInvalid)
		}
		decided[d.ApprovalID] = struct{}{}
	}
	pending := 0
	for _, row := range rows {
		if row.Status != approvalmodel.StatusPending {
			continue
		}
		pending++
		if _, ok := decided[row.ID]; !ok {
			return errors.FieldError(fieldMessageParts, errors.FieldCodeApprovalMissing)
		}
	}
	if pending == 0 {
		return errors.ErrToolApprovalClosed
	}
	return nil
}

// applyAlwaysAllow is OD-3: an approval with "always allow" makes its tool `auto`. It is a repository write inside this
// transaction, audited once per tool actually changed; a tool or app that is gone, or no longer `ask`, is skipped.
func (s *ChatStoreImpl) applyAlwaysAllow(ctx context.Context, tx pgx.Tx, consumed []approvalmodel.Approval, userID uuid.UUID) error {
	for _, approval := range consumed {
		if !approval.Always || approval.ToolID == nil {
			continue
		}
		from, changed, err := s.tools.SetPolicyAlwaysAllow(ctx, tx, *approval.ToolID)
		if err != nil {
			return err
		}
		if !changed {
			continue
		}
		err = audit.Record(ctx, tx, audit.Event{Actor: auditActorUser + userID.String(), Action: auditActionPolicy,
			TargetType: auditTargetTool, TargetID: approval.ToolID.String(), Metadata: map[string]any{
				metaToolID: approval.ToolID.String(), metaFrom: string(from), metaTo: string(appmodel.PolicyAuto), metaReason: auditReasonAlways,
				metaApprovalID: approval.ID,
			}})
		if err != nil {
			return err
		}
	}
	return nil
}

// respondStoredParts turns the parked message's `approval-requested` parts into `approval-responded` (step 4b), so a
// continuation that later dies leaves no live approve button on reload. The update must change exactly one row.
func (s *ChatStoreImpl) respondStoredParts(ctx context.Context, tx pgx.Tx, parked model.Run, decisions []approvalmodel.Decision) error {
	message, err := s.messages.Get(ctx, tx, parked.ConversationID, parked.AssistantMessageID)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	parts, err := model.RespondApprovalParts(message.Parts, decisions)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	message.Parts = parts
	return s.messages.UpdateMessage(ctx, tx, parked.ConversationID, message)
}

// auditDecisions writes one `tool.approval.decided` row per decision (actor: the approving user) and the log line of
// the decision. The log carries ids and the decision only, never the input.
func (s *ChatStoreImpl) auditDecisions(ctx context.Context, tx pgx.Tx, consumed []approvalmodel.Approval, userID uuid.UUID) error {
	for _, approval := range consumed {
		decision := auditDecisionDenied
		if approval.Status == approvalmodel.StatusApproved {
			decision = auditDecisionApproved
		}
		err := audit.Record(ctx, tx, audit.Event{Actor: auditActorUser + userID.String(), Action: auditActionDecided,
			TargetType: auditTargetApproval, TargetID: approval.ID, Metadata: map[string]any{
				metaApprovalID: approval.ID, metaDecision: decision, metaAlways: approval.Always,
			}})
		if err != nil {
			return err
		}
		var waited time.Duration
		if approval.DecidedAt != nil {
			waited = approval.DecidedAt.Sub(approval.CreatedAt)
		}
		s.log.InfoContext(ctx, logApprovalDecided, logging.FieldApprovalID, approval.ID, fieldDecision, decision, logging.FieldDurationMS, waited.Milliseconds())
	}
	return nil
}

// LoadResume reads what a continuation needs from the run it continues: the parked state, the approvals with the
// owner's decisions, and the stored assistant message. A parent whose parked state is gone cannot be continued.
func (s *ChatStoreImpl) LoadResume(ctx context.Context, run model.Run) (model.ResumeState, error) {
	if run.ResumedFromRunID == nil {
		return model.ResumeState{}, errors.ErrInternalError.WithCause(fmt.Errorf("run %s is not a continuation", run.ID))
	}
	state, err := s.runs.ParkedState(ctx, s.pool, *run.ResumedFromRunID)
	if err != nil {
		return model.ResumeState{}, errors.Normalize(err)
	}
	if len(state) == 0 {
		return model.ResumeState{}, errors.ErrInternalError.WithCause(fmt.Errorf("run %s has no parked state", *run.ResumedFromRunID))
	}
	approvals, err := s.approvals.ForRun(ctx, s.pool, *run.ResumedFromRunID)
	if err != nil {
		return model.ResumeState{}, errors.Normalize(err)
	}
	message, err := s.messages.Get(ctx, s.pool, run.ConversationID, run.AssistantMessageID)
	if err != nil {
		return model.ResumeState{}, errors.Normalize(err)
	}
	return model.ResumeState{Parked: state, Approvals: approvals, Message: message}, nil
}

// FailRun is the interrupted and queued-past-deadline transition; false means the row was not the caller's to change.
func (s *ChatStoreImpl) FailRun(ctx context.Context, runID uuid.UUID, code string, onlyIfExpired bool) (bool, error) {
	flipped, err := s.runs.FailRun(ctx, s.pool, runID, code, onlyIfExpired)
	return flipped, errors.Normalize(err)
}

// RunStatus answers NOT_FOUND for a run the user cannot see, whether it is missing, another org's or another user's.
func (s *ChatStoreImpl) RunStatus(ctx context.Context, runID uuid.UUID) (model.Run, error) {
	run, err := s.runs.GetRun(ctx, s.pool, runID)
	if err != nil {
		return model.Run{}, notFoundOrFailure(err, errors.CodeRunNotActive)
	}
	if _, err := s.conversations.GetConversation(ctx, s.pool, run.ConversationID); err != nil {
		return model.Run{}, notFoundOrFailure(err, errors.CodeConversationNotFound)
	}
	return run, nil
}

// notFoundOrFailure hides what the user cannot see behind NOT_FOUND, but an outage stays an outage (never a 404).
func notFoundOrFailure(err error, hidden errors.Code) error {
	if errors.CodeOf(errors.Normalize(err)) == hidden {
		return errors.ErrNotFound
	}
	return errors.Normalize(err)
}

func (s *ChatStoreImpl) SaveSummary(ctx context.Context, conversationID uuid.UUID, summary string, throughSeq int64) error {
	return errors.Normalize(s.conversations.SaveSummary(ctx, s.pool, conversationID, summary, throughSeq))
}

// ListMessagesRange pages the messages compaction folds (afterSeq < seq <= throughSeq, oldest first).
func (s *ChatStoreImpl) ListMessagesRange(ctx context.Context, conversationID uuid.UUID, afterSeq, throughSeq int64, limit int) ([]model.Message, error) {
	if _, err := s.conversations.GetConversation(ctx, s.pool, conversationID); err != nil {
		return nil, errors.Normalize(err)
	}
	messages, err := s.messages.ListRange(ctx, s.pool, conversationID, afterSeq, throughSeq, limit)
	return messages, errors.Normalize(err)
}

// SetTitleIfUntitled is the auto title (R13). The title may have been set meanwhile (a rename during the first run), and
// then the write changes nothing; only a conversation the caller cannot see is NOT_FOUND.
func (s *ChatStoreImpl) SetTitleIfUntitled(ctx context.Context, conversationID uuid.UUID, title string) error {
	err := s.conversations.SetTitleIfUntitled(ctx, s.pool, conversationID, title)
	if stderrors.Is(err, errors.ErrConversationNotFound) {
		if _, getErr := s.conversations.GetConversation(ctx, s.pool, conversationID); getErr == nil {
			return nil
		}
	}
	return errors.Normalize(err)
}

func (s *ChatStoreImpl) ActiveRun(ctx context.Context, runID uuid.UUID) (model.Run, error) {
	run, err := s.runs.GetRun(ctx, s.pool, runID)
	if err != nil {
		return model.Run{}, errors.Normalize(err)
	}
	if _, err := s.conversations.GetConversation(ctx, s.pool, run.ConversationID); err != nil {
		return model.Run{}, errors.ErrRunNotActive
	}
	if run.Status != model.RunStatusRunning {
		return model.Run{}, errors.ErrRunNotActive
	}
	return run, nil
}

// locked runs fn in one transaction that holds the conversation row, so seq, runs and regenerate never race. The
// lock order is always conversation, then run.
func (s *ChatStoreImpl) locked(ctx context.Context, conversationID uuid.UUID, fn func(tx pgx.Tx, conversation model.Conversation) error) error {
	return postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		conversation, err := s.conversations.GetConversationForUpdate(ctx, tx, conversationID)
		if err != nil {
			return err
		}
		return fn(tx, conversation)
	})
}
