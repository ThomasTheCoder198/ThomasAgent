package service

import (
	"context"
	stderrors "errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	budgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/convaccess"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

const (
	// historyProbeTurns is how much history regenerate reads: the last turn holds the message it targets.
	historyProbeTurns = 1
	fieldAgentID      = "agentId"
	fieldModelID      = "modelId"

	logRunBegun      = "chat run begun"
	logPublishFailed = "chat job publish failed; the outbox relay will deliver it"
	logStreamEnded   = "chat stream ended"
	logStopFailed    = "chat stop failed"
	logStopRequested = "chat stop requested"
	logFieldStatus   = "status"
	logStatusFailed  = "chat run status unreadable"
	logRelayFailed   = "chat relay lost the run stream"
	logFieldOutcome  = "outcome"

	outcomeClientGone = "client_gone"
	outcomeRelayed    = "terminal_relayed"
	outcomeNoTerminal = "no_terminal"
)

// ChatService is the API side of a chat run: it starts the run and relays what the worker streams (amendment W,
// ruling PW-2b5). The loop itself is RunService, executed by `core worker`.
type ChatService interface {
	// Begin makes every pre-run check, then starts the run and publishes its job. Every failure is returned before any
	// stream exists, so the controller can answer plain JSON (index R5).
	Begin(ctx context.Context, req model.ChatRequest) (model.StartedRun, error)
	// Follow relays the run's events to emit until the stream ends. It always ends the relay truthfully (RelayEnd):
	// the worker's own terminal event, else an error part. A client that left (ctx done or emit failed) stops a run
	// that is still running.
	Follow(ctx context.Context, run model.StartedRun, emit func(model.Event) error)
	// Stop asks a running run to stop and returns the row's status once the call returns. Stopping a finished run
	// changes nothing; a run the caller cannot see is NOT_FOUND.
	Stop(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error)
}

// PrincipalReader loads the acting principal (declared by its consumer, rule 2; membermiddleware.ContextPrincipalReader
// satisfies it). It is how Begin tells an org member from the admin for the B6 rules: no model choice, no money
// without usage.read.
type PrincipalReader interface {
	Principal(ctx context.Context) (membermodel.Principal, error)
}

type ChatDeps struct {
	// Principals is optional; nil (a worker, a test) means no member rule applies.
	Principals PrincipalReader
	// Attachments gates the file parts of a submit; nil refuses any file part as ATTACHMENT_NOT_FOUND.
	Attachments AttachmentGate
	Checks      ChatChecks
	Store       ChatStarter
	Jobs        JobPublisher
	Stream      StreamFollower
	Control     RunStopper
	Config      config.ChatConfig
	Log         *slog.Logger
	Now         func() time.Time
}

type ChatServiceImpl struct{ deps ChatDeps }

func NewChatService(deps ChatDeps) ChatService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &ChatServiceImpl{deps: deps}
}

func (s *ChatServiceImpl) Begin(ctx context.Context, req model.ChatRequest) (model.StartedRun, error) {
	ctx, err := publicContext(ctx, req)
	if err != nil {
		return model.StartedRun{}, err
	}
	if err := s.preflight(ctx, req); err != nil {
		return model.StartedRun{}, err
	}
	if req.Continuation != nil {
		return s.beginContinuation(ctx, req)
	}
	req, err = s.checkFiles(ctx, req)
	if err != nil {
		return model.StartedRun{}, err
	}
	target, err := s.prepare(ctx, req)
	if err != nil {
		return model.StartedRun{}, err
	}
	if err := s.checkImages(ctx, req, target.agentID); err != nil {
		return model.StartedRun{}, err
	}
	in := convmodel.BeginRunInput{
		ConversationID: target.conversationID, AgentID: target.agentID, Trigger: string(req.Trigger),
		CreateConversation: target.createConversation,
		AssistantMessageID: target.assistantID, Deadline: s.deps.Now().Add(s.deps.Config.RunDeadline),
		RequestedModelID: req.ModelID, Locale: string(req.Lang), MaxKeyRuns: req.MaxKeyRuns,
	}
	if req.Trigger == model.TriggerRegenerate {
		in.RegenerateMessageID = req.MessageID
	} else {
		in.UserMessage = &convmodel.Message{ID: req.Message.ID, Parts: req.Message.Parts}
	}
	run, outboxID, err := s.deps.Store.BeginRun(ctx, in)
	if err != nil {
		return model.StartedRun{}, err
	}
	s.publish(ctx, run, outboxID)
	return model.StartedRun{ConversationID: target.conversationID, RunID: run.ID, AssistantMessageID: run.AssistantMessageID, DeadlineAt: run.DeadlineAt}, nil
}

// preflight is every refusal that needs no state: the member's model choice (D11) first, so a member never learns
// whether the model they named exists; then Validate (a malformed request keeps VALIDATION_FAILED); then D1's daily
// check, before anything is stored or queued, so a refusal is a plain JSON 402. It is not a reservation (Review Focus 1).
func (s *ChatServiceImpl) preflight(ctx context.Context, req model.ChatRequest) error {
	if err := s.refuseMemberModel(ctx, req); err != nil {
		return err
	}
	if err := s.deps.Checks.Validate(req); err != nil {
		return err
	}
	if err := s.deps.Checks.CheckBudget(ctx); err != nil {
		return s.redactBudgetRefusal(ctx, err)
	}
	return nil
}

// refuseMemberModel is D11: only the admin picks a model; a member chats with the Agent's default. It runs before
// anything else, so a member never learns whether the model they named exists.
func (s *ChatServiceImpl) refuseMemberModel(ctx context.Context, req model.ChatRequest) error {
	if req.ModelID != nil && convaccess.IsMember(ctx, s.deps.Principals) {
		return errors.FieldForbidden(fieldModelID)
	}
	return nil
}

// redactBudgetRefusal is D12: a member without usage.read learns that the budget is spent and whose cap it was
// (details.scope), never the amounts.
func (s *ChatServiceImpl) redactBudgetRefusal(ctx context.Context, err error) error {
	if convaccess.Lacks(ctx, s.deps.Principals, permission.UsageRead) {
		return budgetmodel.ScopeOnly(err)
	}
	return err
}

// checkFiles proves the files of a submit are the caller's and ready, before anything is stored or queued: a file still
// processing is a plain 409 and the composer keeps its draft. The request that comes back carries core's stored name and
// media type for every file (in the file list and in the persisted parts), so the vision gate and the stored message
// never rest on what the browser claimed.
func (s *ChatServiceImpl) checkFiles(ctx context.Context, req model.ChatRequest) (model.ChatRequest, error) {
	if req.Trigger != model.TriggerSubmit || len(req.Message.Files) == 0 {
		return req, nil
	}
	if s.deps.Attachments == nil {
		return req, errors.ErrAttachmentNotFound
	}
	canonical, err := s.deps.Attachments.CheckForSend(ctx, req.ConversationID, req.Message.Files)
	if err != nil {
		return req, err
	}
	req.Message, err = withCanonicalFiles(req.Message, canonical)
	return req, err
}

// checkImages proves the images of a submit can be read by the Agent's model or the vision role, so the run never
// starts to fail on them and the composer keeps its draft (R8).
func (s *ChatServiceImpl) checkImages(ctx context.Context, req model.ChatRequest, agentID uuid.UUID) error {
	if req.Trigger != model.TriggerSubmit || len(req.Message.Files) == 0 {
		return nil
	}
	return s.deps.Checks.CheckImages(ctx, agentID, req.ModelID, req.Message.Files)
}

// publicContext puts the public caller of a request into ctx: the visitor of a widget request, the key of an MCP one.
// Any other request passes unchanged.
func publicContext(ctx context.Context, req model.ChatRequest) (context.Context, error) {
	switch req.Channel {
	case model.ChannelWidget:
		if req.WidgetID == nil || req.AgentID == nil || req.VisitorID == "" {
			return ctx, errors.ErrInternalError.WithCause(errors.ErrWidgetRequestIncomplete)
		}
		return WithVisitor(ctx, *req.WidgetID, req.VisitorID, req.SessionID), nil
	case model.ChannelMCP:
		if req.MCPKeyID == uuid.Nil || req.AgentID == nil {
			return ctx, errors.ErrInternalError.WithCause(errors.ErrMCPRequestIncomplete)
		}
		return mcpcaller.With(ctx, mcpcaller.Caller{KeyID: req.MCPKeyID, AgentID: *req.AgentID}), nil
	default:
		return ctx, nil
	}
}

// beginContinuation resumes a parked run from the owner's decisions (M3a R1, R3). Every refusal comes before anything is
// written, so a refused continuation leaves the approvals pending: the daily check (R6), then the parked run and the
// model it asked for (M4: a model deactivated while the run waited fails here), then the one transaction that consumes
// the decisions. It opens no transaction itself and calls no other domain's service.
func (s *ChatServiceImpl) beginContinuation(ctx context.Context, req model.ChatRequest) (model.StartedRun, error) {
	parked, conversation, err := s.deps.Store.ParkedRun(ctx, req.ConversationID, req.Continuation.AssistantMessageID)
	if err != nil {
		return model.StartedRun{}, err
	}
	if err := s.deps.Checks.CheckModel(ctx, conversation.AgentID, parked.RequestedModelID); err != nil {
		return model.StartedRun{}, err
	}
	run, outboxID, err := s.deps.Store.BeginContinuation(ctx, convmodel.BeginContinuationInput{
		ConversationID: req.ConversationID, AssistantMessageID: req.Continuation.AssistantMessageID,
		Decisions: req.Continuation.Decisions, UserID: req.UserID, Deadline: s.deps.Now().Add(s.deps.Config.RunDeadline), Locale: string(req.Lang),
	})
	if err != nil {
		return model.StartedRun{}, err
	}
	s.publish(ctx, run, outboxID)
	return model.StartedRun{ConversationID: req.ConversationID, RunID: run.ID, AssistantMessageID: run.AssistantMessageID, DeadlineAt: run.DeadlineAt}, nil
}

// runTarget is what the pre-run checks settle: the Agent that answers and the id the answer will have.
type runTarget struct {
	conversationID     uuid.UUID
	agentID            uuid.UUID
	assistantID        string
	createConversation bool
}

// prepare runs the model check and settles the conversation. A new conversation is checked first, so a model the Agent
// may not use never leaves an empty conversation behind (finding F2b4-1).
func (s *ChatServiceImpl) prepare(ctx context.Context, req model.ChatRequest) (runTarget, error) {
	if isPublicChannel(req.Channel) {
		return s.preparePublic(ctx, req)
	}
	target, err := s.prepareApp(ctx, req)
	target.conversationID = req.ConversationID
	return target, err
}

func (s *ChatServiceImpl) prepareApp(ctx context.Context, req model.ChatRequest) (runTarget, error) {
	if req.Trigger == model.TriggerRegenerate {
		return s.prepareRegenerate(ctx, req)
	}
	if req.AgentID != nil {
		if err := s.deps.Checks.CheckModel(ctx, *req.AgentID, req.ModelID); err != nil {
			return runTarget{}, err
		}
		return runTarget{agentID: *req.AgentID, assistantID: uuid.NewString(), createConversation: true}, nil
	}
	conversation, _, err := s.deps.Store.EnsureConversation(ctx, req.ConversationID, uuid.Nil, req.UserID)
	if err != nil {
		return runTarget{}, err
	}
	if err := s.deps.Checks.CheckModel(ctx, conversation.AgentID, req.ModelID); err != nil {
		return runTarget{}, err
	}
	return runTarget{agentID: conversation.AgentID, assistantID: uuid.NewString()}, nil
}

// preparePublic settles a public caller's message (a widget visitor's or an MCP key's): no conversation id starts a
// conversation under an id made here with the caller's Agent; a given id must already be the caller's (the store scopes
// the lookup to them), else it is not found, whether it is missing or another owner's. The caller never names the Agent
// or the model.
func (s *ChatServiceImpl) preparePublic(ctx context.Context, req model.ChatRequest) (runTarget, error) {
	agentID := *req.AgentID
	if req.ConversationID == uuid.Nil {
		if err := s.deps.Checks.CheckModel(ctx, agentID, nil); err != nil {
			return runTarget{}, err
		}
		return runTarget{conversationID: uuid.New(), agentID: agentID, assistantID: uuid.NewString(), createConversation: true}, nil
	}
	conversation, _, err := s.deps.Store.EnsureConversation(ctx, req.ConversationID, uuid.Nil, uuid.Nil)
	if err != nil {
		return runTarget{}, err
	}
	if conversation.AgentID != agentID || conversation.Channel != string(req.Channel) {
		return runTarget{}, errors.ErrConversationNotFound
	}
	if err := s.deps.Checks.CheckModel(ctx, agentID, nil); err != nil {
		return runTarget{}, err
	}
	return runTarget{conversationID: req.ConversationID, agentID: agentID, assistantID: uuid.NewString()}, nil
}

// WithVisitor puts the widget visitor into ctx, where the conversation repositories read the owner of every query.
func WithVisitor(ctx context.Context, widgetID uuid.UUID, visitorID string, sessionID uuid.UUID) context.Context {
	return visitorctx.With(ctx, visitorctx.Visitor{ID: visitorID, WidgetID: widgetID, SessionID: sessionID})
}

// prepareRegenerate keeps the dropped answer's id for the new answer (R6). When the last message is the user's (the
// run stopped before it saved an answer, W7) nothing is dropped and the answer needs an id of its own.
func (s *ChatServiceImpl) prepareRegenerate(ctx context.Context, req model.ChatRequest) (runTarget, error) {
	history, err := s.deps.Store.LoadHistory(ctx, req.ConversationID, historyProbeTurns, "")
	if err != nil {
		return runTarget{}, err
	}
	agentID := history.Conversation.AgentID
	if req.AgentID != nil && *req.AgentID != agentID {
		return runTarget{}, errors.FieldError(fieldAgentID, errors.FieldCodeInvalid)
	}
	if err := s.deps.Checks.CheckModel(ctx, agentID, req.ModelID); err != nil {
		return runTarget{}, err
	}
	assistantID := uuid.NewString()
	if n := len(history.Messages); n > 0 && history.Messages[n-1].ID == req.MessageID && history.Messages[n-1].Role == convmodel.RoleAssistant {
		assistantID = req.MessageID
	}
	return runTarget{agentID: agentID, assistantID: assistantID}, nil
}

// publish moves the job to Redis now. A failure is only logged: the run row and its outbox row are committed, and the
// outbox relay delivers the job within its poll interval, so the stream just starts a little later.
func (s *ChatServiceImpl) publish(ctx context.Context, run convmodel.Run, outboxID string) {
	s.deps.Log.InfoContext(ctx, logRunBegun, logging.FieldRunID, run.ID)
	if err := s.deps.Jobs.PublishOne(ctx, outboxID); err != nil {
		s.deps.Log.WarnContext(ctx, logPublishFailed, logging.FieldRunID, run.ID, logging.FieldErrorCode, codeOf(err))
	}
}

func (s *ChatServiceImpl) Follow(ctx context.Context, run model.StartedRun, emit func(model.Event) error) {
	started := s.deps.Now()
	writeFailed := false
	relay := func(event model.Event) error {
		err := emit(event)
		writeFailed = writeFailed || err != nil
		return err
	}
	outcome, err := s.deps.Stream.Follow(ctx, run.RunID, run.DeadlineAt.Add(s.deps.Config.FinishTimeout), relay)
	switch {
	case ctx.Err() != nil || writeFailed:
		s.stopIfRunning(ctx, run)
		s.logEnd(ctx, run, outcomeClientGone, started)
	case outcome == runstream.TerminalRelayed:
		s.logEnd(ctx, run, outcomeRelayed, started)
	default:
		if err != nil {
			s.deps.Log.WarnContext(ctx, logRelayFailed, logging.FieldRunID, run.RunID, logging.FieldErrorCode, codeOf(err))
		}
		_ = emit(s.endWithoutTerminal(ctx, run, outcome))
		s.logEnd(ctx, run, outcomeNoTerminal, started)
	}
}

// endWithoutTerminal is the relay's truthful ending when the worker's terminal event never arrived (W4): the run row
// says what to tell the client. An unreadable row falls back to "reload", the one answer that is always safe.
func (s *ChatServiceImpl) endWithoutTerminal(ctx context.Context, run model.StartedRun, outcome runstream.Outcome) model.Event {
	row, err := s.deps.Store.RunStatus(ctx, run.RunID)
	if err != nil {
		s.deps.Log.WarnContext(ctx, logStatusFailed, logging.FieldRunID, run.RunID, logging.FieldErrorCode, codeOf(err))
		row = convmodel.Run{}
	}
	return runstream.RelayEnd(outcome, row, s.deps.Now(), s.deps.Config.FinishTimeout)
}

// stopIfRunning is the disconnect rule (W6): the browser's Stop aborts its fetch, so a request context that ended
// before a terminal event means "stop", but only while the row still says running. The request context is already
// cancelled, so the work runs on a detached context that keeps the tenant and user it carries.
func (s *ChatServiceImpl) stopIfRunning(ctx context.Context, run model.StartedRun) {
	detached, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.deps.Config.FinishTimeout)
	defer cancel()
	row, err := s.deps.Store.RunStatus(detached, run.RunID)
	if err != nil {
		s.deps.Log.WarnContext(detached, logStatusFailed, logging.FieldRunID, run.RunID, logging.FieldErrorCode, codeOf(err))
		return
	}
	if row.Status != convmodel.RunStatusRunning {
		return
	}
	if err := s.deps.Control.Stop(detached, run.RunID, run.DeadlineAt.Add(s.deps.Config.FinishTimeout)); err != nil {
		s.deps.Log.WarnContext(detached, logStopFailed, logging.FieldRunID, run.RunID, logging.FieldErrorCode, codeOf(err))
	}
}

func (s *ChatServiceImpl) Stop(ctx context.Context, runID uuid.UUID) (status convmodel.RunStatus, err error) {
	// A stop has its own request id; run_id joins it to the run's trail (W9), also when the run is not found.
	defer func() {
		s.deps.Log.InfoContext(ctx, logStopRequested, logging.FieldRunID, runID, logFieldStatus, string(status), logging.FieldErrorCode, codeOf(err))
	}()
	row, err := s.deps.Store.RunStatus(ctx, runID)
	if err != nil {
		return "", err
	}
	if row.Status == convmodel.RunStatusAwaitingApproval {
		return s.stopParked(ctx, runID)
	}
	if row.Status != convmodel.RunStatusRunning {
		return row.Status, nil
	}
	if err := s.deps.Control.Stop(ctx, runID, row.DeadlineAt.Add(s.deps.Config.FinishTimeout)); err != nil {
		return "", err
	}
	if after, err := s.deps.Store.RunStatus(ctx, runID); err == nil {
		row = after
	}
	return row.Status, nil
}

// stopParked is a Stop on a run that waits for the owner: nothing is running, so nothing is published; the store closes
// the approvals, the run and the stored parts in one transaction (R5). A run that stopped waiting meanwhile (a consume, a
// new message or the sweep) is answered with its own status, like a Stop on any finished run.
func (s *ChatServiceImpl) stopParked(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error) {
	cancelled, err := s.deps.Store.CancelParkedRun(ctx, runID)
	if err == nil {
		return cancelled.Status, nil
	}
	if stderrors.Is(err, errors.ErrRunNotActive) {
		if after, statusErr := s.deps.Store.RunStatus(ctx, runID); statusErr == nil {
			return after.Status, nil
		}
	}
	return "", err
}

func (s *ChatServiceImpl) logEnd(ctx context.Context, run model.StartedRun, outcome string, started time.Time) {
	s.deps.Log.InfoContext(context.WithoutCancel(ctx), logStreamEnded, logging.FieldRunID, run.RunID, logFieldOutcome, outcome,
		logging.FieldDurationMS, s.deps.Now().Sub(started).Milliseconds())
}
