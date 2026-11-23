package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

const (
	stepKindModel   = convmodel.StepKindModel
	stepKindTool    = convmodel.StepKindTool
	stepKindRewrite = convmodel.StepKindRewrite
	outcomeSuccess  = convmodel.StepOutcomeSuccess
	outcomeError    = convmodel.StepOutcomeError
	outcomeSkipped  = convmodel.StepOutcomeSkipped
	idPrefixReason  = "r"
	idPrefixText    = "t"

	logRunFinished = "chat run loop finished"
	// logRunParked replaces the finished line for a run that waits for the owner's approval (R21).
	logRunParked     = "chat run parked"
	fieldApprovals   = "approvals"
	logRunSaveError  = "chat run save failed"
	logRunCloseError = "chat run close after save failure failed"
	logStepError     = "chat run step record failed"
	logStopCheck     = "chat run stop check failed"
	// logAppToolsUnavailable is a warning: the run goes on with the KB tools alone, so a DB hiccup in the App source
	// never costs the user their answer.
	logAppToolsUnavailable = "chat app tools unavailable"
	// logExternalToolsUnavailable is the same warning for the MCP source: the run goes on with the tools it has.
	logExternalToolsUnavailable = "chat external tools unavailable"
	logExternalCloseFailed      = "chat mcp sessions close failed"
	logMCPServerDropped         = "chat mcp server dropped"
	logToolsetTruncated         = "chat toolset truncated"
	fieldOffered                = "offered"
	fieldDropped                = "dropped"
	// logRunCapUnavailable is a warning: a cap that cannot be read is no cap, so the run is never stopped by guesswork.
	logRunCapUnavailable = "chat run cap unavailable; the run has no cap"
	logRunCapReached     = "chat run stopped at its cost cap"
	fieldCapUSD          = "cap_usd"
	fieldCostUSD         = "cost_usd"
	// logLedgerFailed is a warning: a ledger failure never fails the run or the probe (R4).
	logLedgerFailed = "chat run ledger write failed"
	// callKeyFormat is the ledger's idempotency key of a run's nth LLM call (R4).
	callKeyFormat = "run:%s:c%d"
	// logSteerDrainFailed is a warning only: steer is best effort and never fails a run.
	logSteerDrainFailed = "chat steer drain failed"
	logSteerApplied     = "chat steer applied"
	fieldStatus         = "status"
	fieldSteps          = "steps"
	fieldCount          = "count"

	// errorCodeCancelled is the error_code of a step or tool part that a Stop or an interruption cut short.
	errorCodeCancelled = "CANCELLED"
)

// run is one agent run: it owns the message builder and the run-wide state. Tool goroutines emit concurrently, so emit
// and the counters are guarded by mu.
type run struct {
	svc *RunServiceImpl
	in  worker.ExecuteInput
	// parent is the handler's run context: it ends at the run deadline, a stream cap or a lost lease, and CauseCode and
	// context.Cause tell which. ctx is the executor's own child: it also ends on a user Stop and on a failed Emit.
	parent context.Context
	ctx    context.Context
	cancel context.CancelCauseFunc
	lang   errors.Lang

	conv     convmodel.Conversation
	agent    agentmodel.Agent
	resolved llmmodel.ResolvedModel
	chat     genkitx.ChatModel
	// role is the role of the model that answers, for llm.call: chat.default, or chat.fast on the fast path.
	role    llmmodel.Role
	history convmodel.History
	// attachments is what the run resolved of its conversation's files, built in prepare (nil before it).
	attachments *attachmentContext
	builder     *uistream.MessageBuilder
	sources     *sourceRegistry
	// channel is where the run's caller sits, read from the stored conversation in prepare (the row is the authority, a
	// continuation included). It filters the toolset, widens the prompt (R15) and rides in the App token and the audit
	// row. visitor and widget are set exactly when the channel is the widget, mcpKey when it is mcp.
	channel model.Channel
	visitor string
	widget  *uuid.UUID
	mcpKey  *uuid.UUID
	// toolset is this run's tool block, built once in prepare: the KB tools plus the Agent's App tools (R17).
	toolset Toolset
	// external is the run's MCP caller, made in prepare when the service has a factory and closed in finish (R7).
	external ExternalCaller
	// inputLen is how many messages the loop started with (the prompt and the history): what a park stores starts after it.
	inputLen int
	// pendingApprovals are the `ask` calls of the current tool batch. parked is the state loop hands to finish when it
	// ends the run waiting for the owner.
	pendingApprovals []approvalmodel.Approval
	parked           model.ParkedRun
	// resume is the parked run this one continues (M3a R1); nil for an ordinary run. capBase is the cost the chain had
	// spent before this run, which the run cap counts on top of this run's own cost (R6).
	resume  *resumeState
	capBase float64

	mu        sync.Mutex
	open      map[string]string // tool calls started and not finished: call id → tool
	kbDropped bool
	// downServers are the MCP servers this run lost (R8): their tools leave the tool block and the user is told once.
	downServers map[uuid.UUID]struct{}
	ids         int
	step        int
	// calls counts the run's LLM calls for their ledger keys, so parallel rewrites and compaction pages each get one.
	calls int
	usage model.RunUsage
	// runCap is the per-run cost cap in USD (D2), read once in prepare; 0 means no cap (none configured, none readable,
	// or no Budget). budgetStopped latches when the run reached it, and from then on no model call starts.
	runCap        float64
	budgetStopped bool
	// answerText is every text delta the run streamed, for the citation check and the run's span (2b-9).
	answerText strings.Builder
	ttft       time.Duration
	started    time.Time
	// emitErr is the first error Emit returned. After it nothing more is written to the stream, and the run can no
	// longer end completed (ruling F2bW2-6): the browser may have missed events the stored message contains.
	emitErr error

	fastOnce     sync.Once
	fast         *genkitx.ChatModel
	fastResolved llmmodel.ResolvedModel

	// noTools is the fast path (O3): the model offers no tools. fullPath is what upgradeToFullPath restores.
	noTools  bool
	fullPath fullPath

	// regenerations counts the answers this run wrote again (M6 6.2-3), against CORE_CHAT_CITATION_REGENERATE_MAX.
	regenerations int

	deciderOnce      sync.Once
	decided          Decider
	decisionResolved llmmodel.ResolvedModel
}

func (s *RunServiceImpl) newRun(parent context.Context, in worker.ExecuteInput) *run {
	ctx, cancel := context.WithCancelCause(parent)
	lang := errors.LangVI
	if in.Run.Locale == convmodel.LocaleEN {
		lang = errors.LangEN
	}
	return &run{
		svc: s, in: in, parent: parent, ctx: ctx, cancel: cancel, lang: lang, role: llmmodel.RoleChatDefault, channel: model.ChannelApp,
		builder: uistream.NewMessageBuilder(), sources: newSourceRegistry(), open: map[string]string{},
		started: s.deps.Now(), usage: model.RunUsage{RunID: in.Run.ID.String()},
	}
}

// emit records the event for the stored message, then writes it to the run stream. After the first stream failure the
// run is cancelled, since nobody can see what it would still produce.
func (r *run) emit(event model.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.builder.Apply(event)
	switch ev := event.(type) {
	case model.TextDelta:
		r.answerText.WriteString(ev.Delta)
	case model.ToolInputAvailable:
		r.open[ev.CallID] = ev.Tool
	case model.ToolOutputAvailable:
		delete(r.open, ev.CallID)
	case model.ToolOutputError:
		delete(r.open, ev.CallID)
	}
	if r.emitErr != nil {
		return
	}
	if err := r.in.Emit(event); err != nil {
		r.emitErr = err
		r.cancel(err)
	}
}

func (r *run) nextID(prefix string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ids++
	return prefix + strconv.Itoa(r.ids)
}

func (r *run) status(key model.StatusKey) {
	r.emit(model.Status{Label: model.StatusLabel(key, r.lang)})
}

func (r *run) execute() (model.Event, error) {
	defer r.cancel(nil)
	stopWatching := r.watchStop()
	defer stopWatching()
	err := r.loadResume() // before Start: a continuation's builder takes the run id from it
	r.emit(model.Start{MessageID: r.in.Run.AssistantMessageID, RunID: r.in.Run.ID})
	if err == nil {
		err = r.prepare()
	}
	if err == nil {
		err = r.work()
	}
	return r.finish(err)
}

// work is the run's body: a continuation goes on from its parked state; every other run answers from the history.
func (r *run) work() error {
	if r.resume != nil {
		err := r.continueRun()
		if err == nil {
			r.checkCitations() // flags only; the conversation was named by the run that parked
		}
		return err
	}
	r.compactIfNeeded() // before the router, which may swap the model to chat.fast
	err := r.answer(r.initialMessages())
	if err == nil {
		// Housekeeping never fails a turn, and it runs before finish so the title is stored before the stream ends.
		r.checkCitations()
		r.titleIfNew()
	} else if stderrors.Is(err, errors.ErrRunParked) {
		r.titleIfNew() // the first question names the conversation even while its first answer waits; there is no answer to check
	}
	return err
}

// answerSoFar is every text delta the run has streamed, steer follow-ups included.
func (r *run) answerSoFar() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.answerText.String()
}

// mayHousekeep gates every housekeeping model call (compaction, citation check, title): none starts once the run
// context ended (Stop, lease loss, deadline, stream failure), a Stop is pending, or the run reached its cost cap (D2).
func (r *run) mayHousekeep() bool {
	return r.ctx.Err() == nil && !r.stopRequested() && !r.overRunCap()
}

// overRunCap is D2: the run's priced cost so far (the total that feeds runs.cost_usd, R3; unknown counts as 0) has
// reached the cap. The loop asks before every model call, so a tool batch that is running finishes and the next model
// step is the one that does not start. It latches, so housekeeping stays off for the rest of the run.
func (r *run) overRunCap() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.budgetStopped {
		return true
	}
	cost := r.chainCostLocked()
	if r.runCap <= 0 || cost < r.runCap {
		return false
	}
	r.budgetStopped = true
	r.svc.deps.Log.InfoContext(r.ctx, logRunCapReached, logging.FieldRunID, r.in.Run.ID, fieldCostUSD, cost, fieldCapUSD, r.runCap)
	return true
}

// chainCostLocked is the priced cost the run cap compares: what the chain spent before this run plus this run's own (R6).
// The caller holds mu.
func (r *run) chainCostLocked() float64 {
	cost := r.capBase
	if r.usage.CostUSD != nil {
		cost += *r.usage.CostUSD
	}
	return cost
}

// loadRunCap reads the run cap once. A failure is one warning and the run goes on with no cap.
func (r *run) loadRunCap() float64 {
	if r.svc.deps.Budget == nil {
		return 0
	}
	capUSD, err := r.svc.deps.Budget.RunCapUSD(r.ctx)
	if err != nil {
		r.svc.deps.Log.WarnContext(r.ctx, logRunCapUnavailable, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
		return 0
	}
	return capUSD
}

// prepare loads what the loop needs: the conversation with its history (the user message BeginRun stored is the last
// one), the Agent, and the chat model (B2-8). A failure here ends the run before it produced anything.
func (r *run) prepare() error {
	history, err := r.svc.deps.Store.LoadHistory(r.ctx, r.in.Run.ConversationID, r.svc.deps.Config.HistoryTurns, r.continuedMessageID())
	if err != nil {
		return err
	}
	agent, err := r.svc.deps.Agents.Get(r.ctx, history.Conversation.AgentID)
	if err != nil {
		return err
	}
	resolved, chat, err := r.svc.chatModel(r.ctx, agent, r.in.Run.RequestedModelID)
	if err != nil {
		return err
	}
	r.history, r.conv, r.agent, r.resolved, r.chat = history, history.Conversation, agent, resolved, chat
	r.setChannel()
	trace.SpanFromContext(r.ctx).SetAttributes(attribute.String(attrChannel, string(r.channel)))
	r.runCap = r.loadRunCap()
	// R0/OD-3: MCP and Composio are never offered to a public caller, so no MCP session is made for one either.
	if factory := r.svc.deps.ExternalCalls; factory != nil && !isPublicChannel(r.channel) {
		r.external = factory.NewRunCaller(r.ctx)
	}
	if err := r.buildToolset(agent.ID); err != nil {
		return err
	}
	if err := r.prepareAttachments(); err != nil {
		return err
	}
	if agent.KBMissing { // R8: an Agent whose KB is gone already runs without kb_* tools; the run says so once
		r.dropKB()
	}
	return nil
}

// setChannel reads where the run's caller sits from the stored conversation, which is the authority.
func (r *run) setChannel() {
	switch r.conv.Channel {
	case convmodel.ChannelWidget:
		r.channel, r.visitor, r.widget = model.ChannelWidget, r.conv.VisitorID, r.conv.WidgetID
	case convmodel.ChannelMCP:
		r.channel, r.mcpKey = model.ChannelMCP, r.conv.MCPKeyID
	}
}

// prepareAttachments resolves the conversation's files and, when one of them is indexed, adds attachment_search. Files
// are an app-channel feature (R2); a public channel never has any, so it resolves nothing.
func (r *run) prepareAttachments() error {
	if isPublicChannel(r.channel) {
		r.attachments = &attachmentContext{blocks: map[uuid.UUID]*ai.Part{}}
		return nil
	}
	if err := r.loadAttachments(); err != nil {
		return err
	}
	if r.attachments.indexed {
		return r.withAttachmentSearch()
	}
	return nil
}

// buildToolset offers the KB tools plus the Agent's enabled App and MCP tools. A source failure is not a run failure: the
// run continues with the tools it has and says so in the log.
func (r *run) buildToolset(agentID uuid.UUID) error {
	var apps []appmodel.OfferedAppTool
	if source := r.svc.deps.AppTools; source != nil && r.svc.deps.Apps != nil {
		var err error
		if apps, err = source.OfferedTools(r.ctx, agentID); err != nil {
			r.svc.deps.Log.WarnContext(r.ctx, logAppToolsUnavailable, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
			apps = nil
		}
	}
	var external []appmodel.OfferedExternalTool
	if source := r.svc.deps.ExternalTools; source != nil && !isPublicChannel(r.channel) {
		var err error
		if external, err = source.OfferedExternalTools(r.ctx, agentID); err != nil {
			r.svc.deps.Log.WarnContext(r.ctx, logExternalToolsUnavailable, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
			external = nil
		}
	}
	set, stats, err := BuildToolset(r.svc.kbSource.KBToolDefs(r.ctx), apps, external, r.channel, r.svc.deps.Config.MaxTools)
	if err != nil {
		return err
	}
	r.toolset = set
	if stats.Dropped > 0 {
		r.svc.deps.Log.WarnContext(r.ctx, logToolsetTruncated, logging.FieldRunID, r.in.Run.ID, fieldOffered, stats.Offered, fieldDropped, stats.Dropped)
	}
	return nil
}

// watchStop turns a published Stop into a cancellation of the run's own context, so a model stream or a tool call that
// is in flight aborts at once. The handler does not cancel its context on Stop, because the run must still save.
func (r *run) watchStop() func() {
	if r.in.Control == nil {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-r.in.Control.Stopped():
			r.cancel(errors.ErrRunStopped)
		case <-r.ctx.Done():
		case <-done:
		}
	}()
	return func() { close(done) }
}

// stopRequested checks the stop key; the loop calls it before each model step and each tool batch (PW-2b4). A check
// that fails is logged and ignored: the published Stop still reaches watchStop.
func (r *run) stopRequested() bool {
	if r.in.Control == nil {
		return false
	}
	stopped, err := r.in.Control.Check(r.ctx)
	if err != nil {
		r.svc.deps.Log.WarnContext(r.ctx, logStopCheck, logging.FieldRunID, r.in.Run.ID, logging.FieldError, err.Error())
		return false
	}
	if stopped {
		r.cancel(errors.ErrRunStopped)
	}
	return stopped
}

// leaseLost reports that this executor no longer owns the run: the handler's heartbeat was refused, or a fenced write
// found another token. Nothing may be written then; whoever took the row over writes its end.
func (r *run) leaseLost() bool {
	return stderrors.Is(context.Cause(r.ctx), errors.ErrRunLeaseLost)
}

// noteLeaseLost stops the run when a fenced write reports the lease is gone.
func (r *run) noteLeaseLost(err error) {
	if stderrors.Is(err, errors.ErrRunLeaseLost) {
		r.cancel(errors.ErrRunLeaseLost)
	}
}

// finish ends the run: it decides the outcome, closes tool parts nobody answered, reports usage, stores the run's end
// with the fenced FinishRun, and returns the terminal event for the handler to write after that.
func (r *run) finish(loopErr error) (model.Event, error) {
	status, failure := convmodel.RunStatusFailed, loopErr
	defer func() { r.endRunSpan(status, failure) }() // every return path, with the final status
	defer r.closeExternal()                          // every return path: a lease lost or a failed save still ends the sessions
	if r.leaseLost() {
		failure = errors.ErrRunLeaseLost
		return nil, errors.ErrRunLeaseLost
	}
	status, failure = r.outcome(loopErr)
	waiting := r.forgetParkedCalls(status) // calls that wait for the owner are not unfinished tools
	r.closeOpenTools(status, failure)
	if status == convmodel.RunStatusCompleted || status == convmodel.RunStatusAwaitingApproval {
		r.emitUsage()
		// Emit may have failed on the usage event itself or tripped a stream cap: re-decide before committing.
		status, failure = r.outcome(redecideErr(status))
		if status != convmodel.RunStatusAwaitingApproval && waiting != nil {
			r.rememberOpenCalls(waiting) // the park did not happen after all: the calls it held are closed like the others
			r.closeOpenTools(status, failure)
		}
	}
	if err := r.commit(status, failure); err != nil {
		status, failure = convmodel.RunStatusFailed, err
		return r.saveFailed(err)
	}
	if status == convmodel.RunStatusAwaitingApproval {
		r.svc.deps.Log.InfoContext(r.ctx, logRunParked, logging.FieldRunID, r.in.Run.ID, fieldApprovals, len(r.pendingApprovals),
			fieldSteps, r.currentStep(), logging.FieldDurationMS, r.svc.deps.Now().Sub(r.started).Milliseconds())
		return model.Finish{Parked: true}, nil
	}
	r.auditCancelledApprovals()
	r.svc.deps.Log.InfoContext(r.ctx, logRunFinished, logging.FieldRunID, r.in.Run.ID, fieldStatus, status, fieldSteps, r.currentStep(),
		logging.FieldErrorCode, codeOf(failure), logging.FieldDurationMS, r.svc.deps.Now().Sub(r.started).Milliseconds())
	if status == convmodel.RunStatusFailed {
		return model.ErrorEvent(failure, r.lang), nil
	}
	return model.Finish{Cancelled: status == convmodel.RunStatusCancelled}, nil // a Stop is not an error
}

// redecideErr is the loop result outcome sees again after the usage event: nothing for a completed run, the park
// signal for a parked one.
func redecideErr(status convmodel.RunStatus) error {
	if status == convmodel.RunStatusAwaitingApproval {
		return errors.ErrRunParked
	}
	return nil
}

// forgetParkedCalls takes the parked calls out of the open-tool set when the run ends waiting for the owner, so
// closeOpenTools does not turn a call that asks for approval into an error. It returns what it took, nil otherwise.
func (r *run) forgetParkedCalls(status convmodel.RunStatus) map[string]string {
	if status != convmodel.RunStatusAwaitingApproval {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	taken := map[string]string{}
	for _, approval := range r.pendingApprovals {
		if tool, ok := r.open[approval.ToolCallID]; ok {
			taken[approval.ToolCallID] = tool
			delete(r.open, approval.ToolCallID)
		}
	}
	return taken
}

func (r *run) rememberOpenCalls(calls map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for callID, tool := range calls {
		r.open[callID] = tool
	}
}

// outcome decides how the run ends. A cap or deadline that cancelled the run context wins, then a failed Emit, so
// `completed` is never committed after either (ruling F2bW2-6). A user Stop only matters when the loop was cut short.
func (r *run) outcome(loopErr error) (convmodel.RunStatus, error) {
	if cause := worker.CauseCode(r.parent); cause != "" {
		return convmodel.RunStatusFailed, errors.New(errors.Code(cause))
	}
	r.mu.Lock()
	emitErr := r.emitErr
	r.mu.Unlock()
	switch {
	case emitErr != nil:
		return convmodel.RunStatusFailed, emitErr
	case loopErr == nil:
		return convmodel.RunStatusCompleted, nil
	case stderrors.Is(loopErr, errors.ErrRunStopped) || stderrors.Is(context.Cause(r.ctx), errors.ErrRunStopped):
		return convmodel.RunStatusCancelled, nil
	case stderrors.Is(loopErr, errors.ErrRunParked):
		return convmodel.RunStatusAwaitingApproval, nil
	case stderrors.Is(loopErr, context.Canceled):
		// The run context ended for no reason the run knows (the worker is going away): the run is interrupted.
		return convmodel.RunStatusFailed, errors.ErrRunInterrupted
	default:
		return convmodel.RunStatusFailed, loopErr
	}
}

// closeOpenTools ends tool parts that never got an output, so a reload never shows a forever-running station.
func (r *run) closeOpenTools(status convmodel.RunStatus, failure error) {
	r.mu.Lock()
	open := make([]string, 0, len(r.open))
	for callID := range r.open {
		open = append(open, callID)
	}
	r.mu.Unlock()
	code := errorCodeCancelled
	if status == convmodel.RunStatusFailed {
		code = codeOf(failure)
	}
	for _, callID := range open {
		r.emit(model.ToolOutputError{CallID: callID, ErrorText: code})
	}
}

func (r *run) emitUsage() {
	r.mu.Lock()
	r.usage.DurationMS = r.svc.deps.Now().Sub(r.started).Milliseconds()
	r.usage.TTFTMS = r.ttft.Milliseconds()
	r.usage.ContextWindow = r.contextWindow()
	usage := r.usage
	r.mu.Unlock()
	r.emit(model.Usage{RunUsage: usage})
}

// commit stores the run's end: a park for a run that waits for the owner, otherwise the fenced FinishRun.
func (r *run) commit(status convmodel.RunStatus, failure error) error {
	if status == convmodel.RunStatusAwaitingApproval {
		return r.savePark()
	}
	return r.save(status, failure)
}

// endRow is the run row and the assistant message the run's end stores. A run that streamed nothing and did not
// complete stores no assistant message, only the run row.
func (r *run) endRow(status convmodel.RunStatus, failure error) (convmodel.Run, convmodel.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row := r.in.Run // Route is set on it by the router, under mu
	row.Status = status
	row.ModelRef = r.resolved.ModelRef
	row.InputTokens, row.OutputTokens, row.CostUSD = r.usage.InputTokens, r.usage.OutputTokens, r.usage.CostUSD
	var assistant convmodel.Message
	if status == convmodel.RunStatusCompleted || !r.builder.Empty() {
		parts, err := r.builder.Parts()
		if err != nil {
			return convmodel.Run{}, convmodel.Message{}, err
		}
		assistant = convmodel.Message{ID: row.AssistantMessageID, Role: roleAssistant, Parts: parts, Metadata: r.builder.Metadata()}
	}
	if status == convmodel.RunStatusFailed {
		row.ErrorCode = codeOf(failure)
	}
	return row, assistant, nil
}

// save stores the message and ends the run in one fenced FinishRun. Approvals the run cut off itself (a cap, a Stop, an
// abort before it could park) go in with it, already cancelled.
func (r *run) save(status convmodel.RunStatus, failure error) error {
	ctx, cancel := r.writeContext()
	defer cancel()
	row, assistant, err := r.endRow(status, failure)
	if err != nil {
		return err
	}
	return r.svc.deps.Store.FinishRun(ctx, r.in.Lease, row, assistant, r.cancelledApprovals()...)
}

// savePark ends the run awaiting the owner in one fenced ParkRun: the message, the parked state and the pending
// approvals.
func (r *run) savePark() error {
	ctx, cancel := r.writeContext()
	defer cancel()
	row, assistant, err := r.endRow(convmodel.RunStatusAwaitingApproval, nil)
	if err != nil {
		return err
	}
	state, err := json.Marshal(r.parked)
	if err != nil {
		return err
	}
	return r.svc.deps.Store.ParkRun(ctx, r.in.Lease, row, assistant, state, r.pendingApprovals)
}

// cancelledApprovals is the approvals of a batch the run could not park, written closed so the audit trail of a call
// the owner never decided still exists (R6).
func (r *run) cancelledApprovals() []approvalmodel.Approval {
	if len(r.pendingApprovals) == 0 {
		return nil
	}
	now := r.svc.deps.Now()
	closed := make([]approvalmodel.Approval, len(r.pendingApprovals))
	for i, approval := range r.pendingApprovals {
		approval.Status, approval.DecidedAt = approvalmodel.StatusCancelled, &now
		closed[i] = approval
	}
	return closed
}

// saveFailed handles a FinishRun that did not commit. A lost lease writes nothing more. Anything else gets one bounded
// attempt to close the run row alone as failed, so the conversation is not held by a `running` row. If that fails
// too, the error goes back to the handler, whose safety net ends the run (the row's deadline would free it later).
func (r *run) saveFailed(saveErr error) (model.Event, error) {
	if stderrors.Is(saveErr, errors.ErrRunLeaseLost) {
		return nil, errors.ErrRunLeaseLost
	}
	r.svc.deps.Log.ErrorContext(r.ctx, logRunSaveError, logging.FieldRunID, r.in.Run.ID, logging.FieldError, saveErr.Error())
	if closeErr := r.closeOnly(); closeErr != nil {
		if stderrors.Is(closeErr, errors.ErrRunLeaseLost) {
			return nil, errors.ErrRunLeaseLost
		}
		r.svc.deps.Log.ErrorContext(r.ctx, logRunCloseError, logging.FieldRunID, r.in.Run.ID, logging.FieldError, closeErr.Error())
		return nil, errors.ErrInternalError.WithCause(closeErr)
	}
	// The answer is not stored, so the stream must not claim success: a reload would show nothing.
	return model.ErrorEvent(errors.ErrInternalError.WithCause(saveErr), r.lang), nil
}

// closeOnly closes the run row with no message on its own write budget: the first FinishRun may have spent the whole
// timeout (Codex round 2 #2), and reusing its context would fail at once.
func (r *run) closeOnly() error {
	ctx, cancel := r.writeContext()
	defer cancel()
	row := r.in.Run
	row.Status, row.ErrorCode, row.ModelRef = convmodel.RunStatusFailed, string(errors.CodeInternalError), r.resolved.ModelRef
	return r.svc.deps.Store.FinishRun(ctx, r.in.Lease, row, convmodel.Message{})
}

// writeContext bounds one persistence write by FinishTimeout and survives the run context's cancellation (Stop,
// deadline): the partial answer is still saved.
func (r *run) writeContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.parent), r.svc.deps.Config.FinishTimeout)
}

// beginStep reserves the number of a logical step (R13). Its LLM call and its run_steps row both carry it, so the
// ledger and the Inspector join on (run_id, step) even when tools and rewrites run in parallel.
func (r *run) beginStep() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.step++
	return r.step
}

// nextCallKey is the ledger key of the run's next LLM call (R4).
func (r *run) nextCallKey() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return fmt.Sprintf(callKeyFormat, r.in.Run.ID, r.calls)
}

type stepDetail interface{}

type routerDetail struct {
	Route         string             `json:"route"`
	Confidence    float64            `json:"confidence"`
	Calibrated    bool               `json:"calibrated"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
}
type promptRunes struct {
	System  int `json:"system"`
	History int `json:"history"`
	Summary int `json:"summary"`
}
type modelDetail struct {
	PromptRunes  promptRunes `json:"promptRunes"`
	ToolsOffered []string    `json:"toolsOffered"`
	// Regenerate marks the extra model step of a regenerated answer (M6 6.2-3); an ordinary step leaves it out.
	Regenerate bool `json:"regenerate,omitempty"`
}
type toolDetail struct {
	// Kind names the rewrite a tool-shaped detail belongs to (stepDetailKindCorrective); tool steps leave it empty.
	Kind        string `json:"kind,omitempty"`
	ToolCallID  string `json:"toolCallId"`
	RagxTraceID string `json:"ragxTraceId,omitempty"`
}
type citationDetail struct {
	Pairs   int `json:"pairs"`
	Flagged int `json:"flagged"`
}
type compactionDetail struct {
	SummarizedTurns int `json:"summarizedTurns"`
}

func (d toolDetail) MarshalJSON() ([]byte, error) {
	type safeToolDetail toolDetail
	value := safeToolDetail(d)
	if !outbound.IsRagxTraceID(value.RagxTraceID) {
		value.RagxTraceID = ""
	}
	return json.Marshal(value)
}

func jsonForDetail(detail stepDetail) []byte {
	encoded, err := json.Marshal(detail)
	if err != nil {
		return []byte(`{}`)
	}
	return encoded
}

// recordStep stores one run_steps row under the number beginStep reserved. A lost lease stops the run; any other
// storage failure is logged and never fails it.
func (r *run) recordStep(number int, kind convmodel.StepKind, name string, outcome convmodel.StepOutcome, err error, usage genkitx.Usage, started time.Time, detail stepDetail) {
	r.recordStepAt(number, kind, name, outcome, err, usage, started, r.svc.deps.Now(), detail)
}

func (r *run) recordStepAt(number int, kind convmodel.StepKind, name string, outcome convmodel.StepOutcome, err error, usage genkitx.Usage, started, finished time.Time, detail stepDetail) {
	detailJSON := jsonForDetail(detail)
	step := convmodel.RunStep{
		RunID: r.in.Run.ID, Step: number, Kind: kind, Name: name, Outcome: outcome, ErrorCode: stepErrorCode(err),
		InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		DurationMS: finished.Sub(started).Milliseconds(), StartedAt: started,
		Detail: detailJSON,
	}
	ctx, cancel := r.writeContext()
	defer cancel()
	if storeErr := r.svc.deps.Store.RecordStep(ctx, r.in.Lease, step); storeErr != nil {
		r.noteLeaseLost(storeErr)
		r.svc.deps.Log.WarnContext(ctx, logStepError, logging.FieldRunID, r.in.Run.ID, logging.FieldError, storeErr.Error())
	}
}

// stepErrorCode is the error_code of a run_steps row: the catalog code, or CANCELLED for a cut-short step.
func stepErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case stderrors.Is(err, context.Canceled):
		return errorCodeCancelled
	default:
		return string(errors.CodeOf(err))
	}
}

// addUsage adds one call's usage to the run totals. The caller passes what logLLM returned, so the cost is the
// ledger's priced one (R3) and run, ledger and data-usage always agree.
func (r *run) addUsage(u genkitx.Usage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.usage.InputTokens += u.InputTokens
	r.usage.OutputTokens += u.OutputTokens
	if u.CostUSD != nil {
		total := *u.CostUSD
		if r.usage.CostUSD != nil {
			total += *r.usage.CostUSD
		}
		r.usage.CostUSD = &total
	}
}

func (r *run) currentStep() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.step
}

// loop is R4: one model step, then the step's tools in parallel, until the model answers without tools. The stop key
// is checked before each model step and each tool batch (PW-2b4). Steer texts join the input before a step (when the
// bus woke the run) and once more after an answer (B2-10).
func (r *run) loop(messages []*ai.Message) error {
	r.inputLen = len(messages)
	return r.loopFrom(messages, 0)
}

// loopFrom is the loop starting at a given step: a continuation starts where the parked run stopped, so MaxSteps bounds
// the whole chain (R6). The stop and the cost cap are asked before the step limit, so a chain that is out of money says
// so instead of reporting the limit it would have hit one step later.
func (r *run) loopFrom(messages []*ai.Message, firstStep int) error {
	for step := firstStep; ; step++ {
		if err := r.stepBlocker(); err != nil { // before steer, so a text the run will not use stays queued
			return err
		}
		if step >= r.svc.deps.Config.MaxSteps {
			return errors.ErrRunStepLimit
		}
		messages, _ = r.applySteer(messages, false)
		result, err := r.modelStep(messages, r.toolRefs())
		if err != nil {
			return err
		}
		if r.leaseLost() {
			return errors.ErrRunLeaseLost
		}
		messages = append(messages, result.response.Message)
		requests := result.response.ToolRequests()
		if len(requests) == 0 {
			var steered bool
			if messages, steered = r.lastLook(step, messages); !steered {
				return nil
			}
			continue
		}
		var abort error
		if messages, abort = r.toolStep(messages, requests, result.reasoned, step); abort != nil {
			return abort
		}
	}
}

// toolStep runs the tool batch of one model step and adds the responses to the model input. It returns the stop or
// the failureMode abort (R19) that ends the run: the tool parts are stored with their errors and no model step follows.
// A batch with `ask` calls ends the run too: see parkBatch.
func (r *run) toolStep(messages []*ai.Message, requests []*ai.Part, reasoned bool, step int) ([]*ai.Message, error) {
	if r.stopRequested() {
		return messages, errors.ErrRunStopped
	}
	if !reasoned {
		key, app := r.toolset.StatusFor(requests[0].ToolRequest.Name)
		r.emit(model.Status{Label: model.StatusLabelFor(key, r.lang, app)})
	}
	responses, abort := r.runTools(requests)
	if abort == nil && len(r.pendingApprovals) > 0 {
		return messages, r.parkBatch(messages, responses, step)
	}
	return append(messages, ai.NewMessage(ai.RoleTool, nil, responses...)), abort
}

// parkBatch ends the run after a tool batch that has `ask` calls (R1, R2): the auto and KB calls already ran, the ask
// calls wait for the owner. A run that reached its cost cap, or was stopped, does not park (R6): finish writes the
// approvals cancelled. Otherwise the model messages of this run, ending with the one that asked, and the responses
// produced so far become the parked state, and the loop returns the park signal.
func (r *run) parkBatch(messages []*ai.Message, responses []*ai.Part, step int) error {
	if r.overRunCap() {
		return errors.ErrRunBudgetExceeded
	}
	if r.stopRequested() {
		return errors.ErrRunStopped
	}
	sources, next, err := r.sources.snapshot()
	if err != nil {
		return err
	}
	r.parked = model.ParkedRun{Version: model.ParkedRunVersion, Messages: slices.Clone(messages[r.inputLen:]), PartialResponses: responses,
		Sources: sources, NextSource: next, StepsUsed: step + 1, ChainCostUSD: r.chainCost(), OriginRunID: r.originRunID()}
	return errors.ErrRunParked
}

// chainCost is the priced cost of the whole chain of runs so far: the parents' (capBase) and this run's own.
func (r *run) chainCost() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chainCostLocked()
}

// stepBlocker is why the next model step must not start: a Stop is pending, or the run reached its cost cap (D2).
func (r *run) stepBlocker() error {
	switch {
	case r.stopRequested():
		return errors.ErrRunStopped
	case r.overRunCap():
		return errors.ErrRunBudgetExceeded
	default:
		return nil
	}
}

// lastLook is B2-10: after an answer the run drains steer once more, and a text found there gets one more step. It is
// skipped when no step is left, so a complete answer is never failed (RUN_STEP_LIMIT) for a text the run could not
// use; that text expires with the run.
func (r *run) lastLook(step int, messages []*ai.Message) ([]*ai.Message, bool) {
	if step+1 >= r.svc.deps.Config.MaxSteps {
		return messages, false
	}
	return r.applySteer(messages, true)
}

// applySteer adds the waiting steer texts to the model input, one user turn each, and tells the stream (R17). Between
// steps it drains only when woken; the last look (final) always drains, which also finds a text whose wake nobody
// heard. Steer is best effort: a failed drain is logged and the run goes on.
func (r *run) applySteer(messages []*ai.Message, final bool) ([]*ai.Message, bool) {
	if r.in.Control == nil {
		return messages, false
	}
	if !final {
		select {
		case <-r.in.Control.Steered():
		default:
			return messages, false
		}
	}
	texts, err := r.in.Control.DrainSteer(r.ctx)
	if err != nil {
		r.svc.deps.Log.WarnContext(r.ctx, logSteerDrainFailed, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
		return messages, false
	}
	if len(texts) == 0 {
		return messages, false
	}
	for _, text := range texts {
		messages = append(messages, ai.NewUserTextMessage(text))
		r.emit(model.Steer{Text: text})
	}
	r.svc.deps.Log.InfoContext(r.ctx, logSteerApplied, logging.FieldRunID, r.in.Run.ID, fieldCount, len(texts))
	r.upgradeToFullPath(reasonSteer)
	return messages, true
}

func (r *run) toolRefs() []ai.ToolRef {
	r.mu.Lock()
	defer r.mu.Unlock()
	skipKB := r.kbDropped || r.agent.KBMissing
	switch {
	case r.noTools:
		return nil
	case !skipKB && len(r.downServers) == 0:
		return r.toolset.Refs()
	}
	return r.toolset.RefsWithout(func(tool OfferedTool) bool {
		if tool.isExternal() {
			_, down := r.downServers[tool.External.ServerID]
			return down
		}
		return skipKB && tool.Kind == ToolKindKB
	})
}

// dropServer is R8: the run lost an MCP server (it cannot be reached or refused the credentials). It reports whether
// this is the first time, so the user is told once however many calls hit the server.
func (r *run) dropServer(serverID uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, already := r.downServers[serverID]; already {
		return false
	}
	if r.downServers == nil {
		r.downServers = map[uuid.UUID]struct{}{}
	}
	r.downServers[serverID] = struct{}{}
	return true
}

// closeExternal ends the run's MCP sessions on a context the run's Stop or deadline cannot cancel, within the finish
// timeout, so a cancelled run never leaves a connection open.
func (r *run) closeExternal() {
	if r.external == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.ctx), r.svc.deps.Config.FinishTimeout)
	defer cancel()
	if err := r.external.Close(ctx); err != nil {
		r.svc.deps.Log.WarnContext(ctx, logExternalCloseFailed, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
	}
}

// callable says whether the model may call an offered tool now: not on the fast path, and not a KB tool once the KB is
// gone. App tools do not depend on the KB.
func (r *run) callable(tool OfferedTool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.noTools:
		return false
	case tool.Kind == ToolKindKB:
		return !r.kbDropped && !r.agent.KBMissing
	case tool.isExternal():
		// Without a caller the call is refused as an unknown tool. An `ask` tool is parked by askForApproval before it
		// gets here, so a call that reaches the caller is `auto` or was approved.
		return r.external != nil
	default:
		return true
	}
}

// serverDown says the tool's MCP server was dropped from this run (R8): its calls are answered at once, never parked.
func (r *run) serverDown(tool OfferedTool) bool {
	if !tool.isExternal() {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, down := r.downServers[tool.External.ServerID]
	return down
}

func (r *run) dropKB() {
	r.mu.Lock()
	already := r.kbDropped
	r.kbDropped = true
	r.mu.Unlock()
	if !already {
		r.status(model.StatusKBDeleted)
	}
}

// codeOf guards errors.CodeOf, which panics on nil (index amendment 6).
func codeOf(err error) string {
	if err == nil {
		return ""
	}
	return string(errors.CodeOf(err))
}

// contextWindow is R18: the chat model's window, or the configured default when the provider did not report one. It
// is chat.default's, also on the fast path, because the UI meter and O1 compaction measure that model's context.
func (r *run) contextWindow() int {
	resolved := r.resolved
	if r.noTools {
		resolved = r.fullPath.resolved
	}
	if resolved.ContextWindow != nil && *resolved.ContextWindow > 0 {
		return *resolved.ContextWindow
	}
	return r.svc.deps.Config.DefaultContextWindow
}
