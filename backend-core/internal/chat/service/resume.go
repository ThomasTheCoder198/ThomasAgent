package service

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/firebase/genkit/go/ai"
	"golang.org/x/sync/errgroup"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	// hintDenied tells the model what a denial means: the owner said no, so it must not try again (R19: a denial is not a
	// failure for failureMode).
	hintDenied = "The owner denied this call; do not retry it. Tell the user what was not done."

	logHashMismatch = "approved input hash mismatch"

	auditStatusDenied = approvalmodel.AuditStatusDenied
)

// continuationState is what a continuation carries from the run it continues: the parked state, and the owner's decisions by
// tool call id (the approval rows the parked run wrote and the continuation's Begin consumed).
type continuationState struct {
	parked    model.ParkedRun
	approvals map[string]approvalmodel.Approval
}

// continuedMessageID is the assistant message a continuation writes into; the history leaves it out because the run
// rebuilds it from the parked state (R1). An ordinary run continues nothing.
func (r *run) continuedMessageID() string {
	if r.in.Run.ResumedFromRunID == nil {
		return ""
	}
	return r.in.Run.AssistantMessageID
}

// loadResume reads the parked state of the run this one continues and seeds what the loop shares across the chain: the
// message builder (so the stored message goes on instead of starting again), the source numbering, and the cost the
// run cap counts. It runs before Start is emitted, because the builder takes the run id from Start. An ordinary run
// does nothing.
func (r *run) loadResume() error {
	if r.in.Run.ResumedFromRunID == nil {
		return nil
	}
	state, err := r.svc.deps.Store.LoadResume(r.ctx, r.in.Run)
	if err != nil {
		return err
	}
	var parked model.ParkedRun
	if err := json.Unmarshal(state.Parked, &parked); err != nil {
		return errors.ErrInternalError.WithCause(fmt.Errorf("decode parked state: %w", err))
	}
	if parked.Version != model.ParkedRunVersion || len(parked.Messages) == 0 {
		return errors.ErrInternalError.WithCause(fmt.Errorf("parked state version %d with %d messages", parked.Version, len(parked.Messages)))
	}
	builder, err := uistream.ResumeMessageBuilder(state.Message.Parts)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	if err := r.sources.restore(parked.Sources, parked.NextSource); err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	decided := make(map[string]approvalmodel.Approval, len(state.Approvals))
	for _, approval := range state.Approvals {
		decided[approval.ToolCallID] = approval
	}
	r.builder, r.capBase = builder, parked.ChainCostUSD
	r.resume = &continuationState{parked: parked, approvals: decided}
	return nil
}

// continueRun is the loop of a continuation (R1, R2): the decided calls of the parked batch get their responses, then
// the same loop goes on from the step the parked run reached. It never goes through the router, compaction or the
// follow-up rewrite: the first answer already chose its path, and a fast path would strip the tools mid-chain.
func (r *run) continueRun() error {
	parked := r.resume.parked
	messages := r.initialMessages()
	r.inputLen = len(messages) // taken before the parked messages join, so a park again stores the whole chain's exchange
	requests := toolRequestParts(parked.Messages[len(parked.Messages)-1])
	if len(requests) != len(parked.PartialResponses) {
		return errors.ErrInternalError.WithCause(fmt.Errorf("parked batch has %d requests and %d response slots", len(requests), len(parked.PartialResponses)))
	}
	responses, abort := r.answerParkedCalls(requests, parked.PartialResponses)
	if abort != nil {
		return abort
	}
	messages = append(messages, parked.Messages...)
	messages = append(messages, ai.NewMessage(ai.RoleTool, nil, responses...))
	return r.loopFrom(messages, parked.StepsUsed)
}

// toolRequestParts are the tool requests of a model message, in order: the same list the loop took the batch from.
func toolRequestParts(message *ai.Message) []*ai.Part {
	var requests []*ai.Part
	for _, part := range message.Content {
		if part != nil && part.IsToolRequest() {
			requests = append(requests, part)
		}
	}
	return requests
}

// answerParkedCalls fills every empty slot of the parked batch (R2): one response per request, in request order, so the
// next model step sees exactly what a run that never parked would have seen. A denied call never runs; an approved one
// runs once, with the input the run parked with and the Idempotency-Key of the origin run. The second result is the
// stop or the failureMode abort (R19) that ends the run.
func (r *run) answerParkedCalls(requests, partial []*ai.Part) ([]*ai.Part, error) {
	responses := make([]*ai.Part, len(requests))
	copy(responses, partial)
	fetched := make([]toolFetch, len(requests))
	approved := false
	for i, part := range requests {
		if responses[i] != nil {
			continue
		}
		fetched[i] = r.decidedCall(part.ToolRequest)
		approved = approved || fetched[i].done == nil
	}
	if approved && r.stopRequested() {
		r.auditStoppedApprovals(fetched)
		return nil, errors.ErrRunStopped
	}
	r.callApproved(fetched)
	var abort error
	for i := range fetched {
		if responses[i] != nil {
			continue
		}
		if fetched[i].done != nil {
			responses[i] = fetched[i].done
			continue
		}
		var failed error
		responses[i], failed = r.presentTool(fetched[i])
		if abort == nil {
			abort = failed
		}
	}
	return responses, abort
}

// decidedCall answers one empty slot from the owner's decision: a denial or an unmatched slot is answered at once, an
// approved call comes back ready to run (done is nil).
func (r *run) decidedCall(request *ai.ToolRequest) toolFetch {
	decision, known := r.resume.approvals[safeToolCallID(request.Ref)]
	switch {
	case !known || (decision.Status != approvalmodel.StatusApproved && decision.Status != approvalmodel.StatusDenied):
		return r.unansweredCall(request, decision, known)
	case decision.Status == approvalmodel.StatusDenied:
		return r.deniedCall(request, decision)
	default:
		return r.approvedCall(request, decision)
	}
}

// callApproved runs the approved calls, at most MaxParallelTools at a time, like a fresh batch.
func (r *run) callApproved(fetched []toolFetch) {
	group, groupCtx := errgroup.WithContext(r.ctx)
	group.SetLimit(r.svc.deps.Config.MaxParallelTools)
	for i := range fetched {
		if fetched[i].done != nil || fetched[i].request == nil {
			continue
		}
		group.Go(func() error {
			r.executeApproved(groupCtx, &fetched[i])
			return nil
		})
	}
	_ = group.Wait()
}

// approvalResponse tells the stream (and the stored message) what the owner decided for one call.
func (r *run) approvalResponse(request *ai.ToolRequest, decision approvalmodel.Approval, tool OfferedTool, known bool) string {
	callID := safeToolCallID(request.Ref)
	event := model.ToolApprovalResponse{CallID: callID, ApprovalID: decision.ID, Approved: decision.Status == approvalmodel.StatusApproved, Line: model.LineApp}
	if _, askable := tool.approvalToolID(); known && askable {
		event.Line, event.Source = tool.station()
	}
	r.emit(event)
	return callID
}

// deniedCall closes a call the owner denied: it never runs, the model is told not to retry it, and the denial is audited
// with its approver. A denial is not a failure of the tool, so failureMode never sees it.
func (r *run) deniedCall(request *ai.ToolRequest, decision approvalmodel.Approval) toolFetch {
	tool, known := r.toolset.Lookup(request.Name)
	callID := r.approvalResponse(request, decision, tool, known)
	step, started := r.beginStep(), r.svc.deps.Now()
	r.emit(model.ToolOutputDenied{CallID: callID})
	r.recordStep(step, stepKindTool, boundedToolName(request.Name), outcomeSkipped, errors.ErrToolApprovalDenied, genkitx.Usage{}, started, toolDetail{ToolCallID: callID})
	r.auditTool(r.decidedAudit(request, callID, decision, tool, known, auditStatusDenied, errors.ErrToolApprovalDenied))
	return toolFetch{done: toolError(request, errors.ErrToolApprovalDenied, hintDenied)}
}

// auditStoppedApprovals writes the audit row of every approved call a Stop cut off before it could run (R20): its
// approval is already consumed, so this row is the only trace that the call was approved and never made. Calls that were
// already answered (a denial, a refusal) wrote their own row.
func (r *run) auditStoppedApprovals(fetched []toolFetch) {
	for _, f := range fetched {
		if f.done != nil || f.request == nil {
			continue
		}
		audited := toolAudit{ModelName: f.request.Name, CallID: f.callID, InputSHA: f.inputSHA, Status: auditStatusCancelled,
			ApprovalID: f.approvalID, ApproverID: f.approverID}
		audited.setTool(f.tool)
		r.auditTool(audited)
	}
}

// unansweredCall is a slot whose approval is missing, not decided, or closed without an answer (a parked state the
// approvals no longer match): it fails closed and the call never runs. The stream closes its part like every other path
// does: `tool-output-denied` when the approval itself closed (expired, cancelled, superseded: the same state the stored
// parts of such a run carry), `tool-output-error` otherwise.
func (r *run) unansweredCall(request *ai.ToolRequest, decision approvalmodel.Approval, known bool) toolFetch {
	callID := safeToolCallID(request.Ref)
	if known && closedWithoutAnswer(decision.Status) {
		r.emit(model.ToolOutputDenied{CallID: callID})
	} else {
		r.emit(model.ToolOutputError{CallID: callID, ErrorText: codeOf(errors.ErrInternalError)})
	}
	step, started := r.beginStep(), r.svc.deps.Now()
	r.recordStep(step, stepKindTool, boundedToolName(request.Name), outcomeError, errors.ErrInternalError, genkitx.Usage{}, started, toolDetail{ToolCallID: callID})
	audited := toolAudit{ModelName: request.Name, CallID: callID, Status: auditStatusError, ErrorCode: string(errors.CodeInternalError)}
	if tool, known := r.toolset.Lookup(request.Name); known {
		audited.setTool(tool)
	}
	r.auditTool(audited)
	return toolFetch{done: toolError(request, errors.ErrInternalError, hintDefault)}
}

// closedWithoutAnswer is an approval that ended with no decision from the owner.
func closedWithoutAnswer(status approvalmodel.Status) bool {
	switch status {
	case approvalmodel.StatusExpired, approvalmodel.StatusCancelled, approvalmodel.StatusSuperseded:
		return true
	default:
		return false
	}
}

// approvedCall checks an approved call before it runs and returns it ready to execute, or already answered. Its input
// is the parked one, never the browser's (R3): the hash must still match what the owner approved, the tool must still
// be offered, and the input must still pass the current schema.
func (r *run) approvedCall(request *ai.ToolRequest, decision approvalmodel.Approval) toolFetch {
	tool, known := r.toolset.Lookup(request.Name)
	callID := r.approvalResponse(request, decision, tool, known)
	r.markOpen(callID, request.Name)
	rej := r.newRejection(request, hintBadInput)
	rej.callID = callID
	if _, askable := tool.approvalToolID(); !known || !askable || !r.callable(tool) {
		return r.refuseApproved(rej, decision, errors.ErrToolApprovalClosed, hintUnknownTool, auditStatusRejected)
	}
	input, err := scrubInput(request.Input)
	if err != nil {
		return r.refuseApproved(rej, decision, errors.ErrInternalError, hintDefault, auditStatusError)
	}
	inputSHA, err := InputSHA256(input)
	if err != nil || inputSHA != decision.InputSHA256 {
		r.svc.deps.Log.ErrorContext(r.ctx, logHashMismatch, logging.FieldRunID, r.in.Run.ID, logging.FieldApprovalID, decision.ID)
		return r.refuseApproved(rej, decision, errors.ErrInternalError, hintDefault, auditStatusError)
	}
	rej.inputSHA = inputSHA
	if err := validateAppInput(tool.Schema, request.Input); err != nil {
		return r.refuseApproved(rej, decision, errors.ErrValidationFailed, hintBadInput, auditStatusRejected)
	}
	approver := ""
	if decision.DecidedBy != nil {
		approver = decision.DecidedBy.String()
	}
	return toolFetch{request: request, tool: tool, callID: callID, step: rej.step, started: rej.started, inputSHA: inputSHA,
		approvalID: decision.ID, approverID: approver, resumeInput: input}
}

// refuseApproved answers an approved call that must not run: the tool part ends with the error, the step and the audit
// row say why, and the model gets the catalog error. The approval was consumed, so this is the call's final answer.
func (r *run) refuseApproved(rej rejection, decision approvalmodel.Approval, cause error, hint, status string) toolFetch {
	request, callID := rej.request, rej.callID
	r.emit(model.ToolOutputError{CallID: callID, ErrorText: codeOf(cause)})
	r.recordStep(rej.step, stepKindTool, boundedToolName(request.Name), outcomeError, cause, genkitx.Usage{}, rej.started, toolDetail{ToolCallID: callID})
	audited := r.decidedAudit(request, callID, decision, rej.tool, rej.known, status, cause)
	audited.InputSHA = rej.inputSHA
	r.auditTool(audited)
	return toolFetch{done: toolError(request, cause, hint)}
}

// decidedAudit is the audit row of a call that had an approval: it names the approval and who decided it.
func (r *run) decidedAudit(request *ai.ToolRequest, callID string, decision approvalmodel.Approval, tool OfferedTool, known bool, status string, cause error) toolAudit {
	audited := toolAudit{ModelName: request.Name, CallID: callID, InputSHA: decision.InputSHA256, Status: status, ErrorCode: codeOf(cause),
		ApprovalID: decision.ID}
	if decision.DecidedBy != nil {
		audited.ApproverID = decision.DecidedBy.String()
	}
	if known {
		audited.setTool(tool)
	}
	return audited
}

// executeApproved calls the App or the MCP server with the parked input. An App call keeps the Idempotency-Key of the run
// that first asked, so a retry after the park can never repeat the side effect (R12); an MCP call goes through the
// continuation's own run caller (its own session per server).
func (r *run) executeApproved(ctx context.Context, f *toolFetch) {
	if f.tool.isExternal() {
		f.external, f.err = r.callExternal(ctx, *f.tool.External, f.resumeInput)
	} else {
		f.app, f.err = r.callApp(ctx, f.tool, f.resumeInput, f.callID)
	}
	f.duration = r.svc.deps.Now().Sub(f.started).Milliseconds()
}

// markOpen records a call whose tool part waits for its output, so a Stop or a failure that ends the run still closes it.
func (r *run) markOpen(callID, tool string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.open[callID] = tool
}
