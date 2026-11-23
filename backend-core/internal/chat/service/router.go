package service

import (
	"context"
	stderrors "errors"

	"github.com/firebase/genkit/go/ai"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	stepKindRouter    = convmodel.StepKindRouter
	logRouterFailed   = "chat router failed"
	logDeciderMissing = "chat decider unavailable"
	logRouteUpgraded  = "chat route upgraded"
	fieldReason       = "reason"
	// reasonSteer is why a fast-path run went back to the full path: the user's new text may need the KB.
	reasonSteer = "steer"
)

var fastRoutes = []string{RouteSmalltalk, RouteOutOfScope}

// fullPath is the model a fast-path run set aside, so a steer can bring it back.
type fullPath struct {
	chat     genkitx.ChatModel
	resolved llmmodel.ResolvedModel
}

// decider resolves role decision once per run; nil when neither decision nor chat.fast is assigned.
func (r *run) decider() Decider {
	r.deciderOnce.Do(func() {
		resolved, err := r.svc.deps.Models.Resolve(r.ctx, llmmodel.RoleDecision)
		if err != nil {
			if !stderrors.Is(err, errors.ErrLLMRoleNotAssigned) {
				r.logDeciderMissing(err)
			}
			return
		}
		decider, err := pickDecider(r.ctx, r.svc.deps.Registry, resolved)
		if err != nil {
			r.logDeciderMissing(err)
			return
		}
		r.decided, r.decisionResolved = decider, resolved
	})
	return r.decided
}

func (r *run) logDeciderMissing(err error) {
	r.svc.deps.Log.WarnContext(r.ctx, logDeciderMissing, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
}

// answer is O3: a calibrated, confident smalltalk/out-of-scope verdict answers on chat.fast without tools; every
// other outcome, including any failure, takes the full loop (index Review Focus #5). The loop keeps its own Stop,
// lease and steer checks on both paths.
func (r *run) answer(messages []*ai.Message) error {
	if r.overRunCap() { // compaction may already have spent the cap: no router call either
		return errors.ErrRunBudgetExceeded
	}
	// A prompt that carries an image part the answering model reads natively stays on that model: chat.fast may not see.
	if !r.hasNativeImage() && r.routeFast(messages) {
		r.takeFastPath()
	}
	if r.ctx.Err() != nil { // a Stop, deadline or lost lease during the decision: the loop would only find it too
		return context.Canceled
	}
	return r.loop(r.withFollowUpHint(messages))
}

// takeFastPath swaps the run to chat.fast with no tools. chat.fast unassigned or unusable keeps the full path (B2-13).
func (r *run) takeFastPath() {
	fast := r.fastModel(r.ctx)
	if fast == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fullPath = fullPath{chat: r.chat, resolved: r.resolved}
	r.chat, r.resolved, r.role, r.noTools = *fast, r.fastResolved, llmmodel.RoleChatFast, true
}

// upgradeToFullPath brings a fast-path run back to chat.default and the Agent's tools for its remaining steps. The
// router judged only the first message, so a steer can need what the fast path cannot give; it is not asked again.
func (r *run) upgradeToFullPath(reason string) {
	r.mu.Lock()
	if !r.noTools {
		r.mu.Unlock()
		return
	}
	r.chat, r.resolved, r.role, r.noTools = r.fullPath.chat, r.fullPath.resolved, llmmodel.RoleChatDefault, false
	r.mu.Unlock()
	r.svc.deps.Log.InfoContext(r.ctx, logRouteUpgraded, logging.FieldRunID, r.in.Run.ID, fieldReason, reason)
}

// routeFast asks the decider for a route and reports whether the fast path applies. The router skips itself when it
// is off, when no decider resolves, on the chat fallback (R16: its confidence is not calibrated) and when a Stop is
// already pending.
func (r *run) routeFast(messages []*ai.Message) bool {
	if !r.svc.deps.Config.RouterEnabled {
		return false
	}
	decider := r.decider()
	if decider == nil {
		return false
	}
	if _, fallback := decider.(chatDecider); fallback {
		return false
	}
	if r.stopRequested() {
		return false
	}
	step := r.beginStep()
	callKey := r.nextCallKey()
	started := r.svc.deps.Now()
	routeCtx, cancel := context.WithTimeout(r.ctx, r.svc.deps.DecisionTimeout)
	defer cancel()
	callCtx, attempts := genkitx.WithAttempts(routeCtx)
	decision, usage, err := decider.Route(callCtx, RouteInput{
		Question: lastUserText(messages), AgentInstructions: r.agent.Instructions, KBName: r.agent.KBName,
	})
	if r.ctx.Err() != nil { // the run ended meanwhile; an expired DecisionTimeout is a failed decision, not a cancellation
		err = context.Canceled
	}
	r.addUsage(r.logLLM(step, callKey, llmmodel.RoleDecision, r.decisionResolved, usage, llmTiming{started: started, attempts: attempts.Count()}, "", err))
	if err != nil {
		r.recordStep(step, stepKindRouter, "", outcomeError, err, usage, started, struct{}{})
		if r.ctx.Err() == nil {
			r.svc.deps.Log.WarnContext(r.ctx, logRouterFailed, logging.FieldRunID, r.in.Run.ID, logging.FieldErrorCode, codeOf(err))
		}
		return false
	}
	r.recordStep(step, stepKindRouter, decision.Route, outcomeSuccess, nil, usage, started, routerDetail(decision))
	r.mu.Lock()
	r.in.Run.Route = decision.Route
	r.mu.Unlock()
	return r.fastPath(decision)
}

// fastPath is the fast-path predicate: a calibrated verdict for a fast route whose FastScore (the probability of
// smalltalk plus out_of_scope) reaches that route's threshold. A kb or tool verdict never qualifies, whatever the
// thresholds; an uncalibrated score is never trusted.
func (r *run) fastPath(d RouteDecision) bool {
	return d.Calibrated && d.FastRoute() && d.FastScore() >= r.svc.deps.Config.RouterThresholdFor(d.Route)
}

// lastUserText is the newest user message: the question the router judges.
func lastUserText(messages []*ai.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == ai.RoleUser {
			return messages[i].Text()
		}
	}
	return ""
}
