package service

import (
	"context"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
)

// ObservedRun is one run the external tests execute while reading its state from inside a provider call. Execute
// builds its run internally, so tests that need the *run take this seam instead of a production accessor.
type ObservedRun struct{ r *run }

func NewObservedRun(svc RunService, ctx context.Context, in worker.ExecuteInput) *ObservedRun {
	return &ObservedRun{r: svc.(*RunServiceImpl).newRun(ctx, in)}
}

func (o *ObservedRun) Execute() (model.Event, error) { return o.r.execute() }

// CallsStarted is how many LLM call keys the run has reserved (R4).
func (o *ObservedRun) CallsStarted() int {
	o.r.mu.Lock()
	defer o.r.mu.Unlock()
	return o.r.calls
}

// RunTools hands the loop's tool runner requests as a provider could not: genkit gives every request without an id a
// generated one before the loop sees it, so only this seam reaches the branch for a request with an empty Ref. The run
// reads the KB the test names and the KB-only toolset, as prepare would set them.
func (o *ObservedRun) RunTools(kbID uuid.UUID, requests ...*ai.ToolRequest) []*ai.Part {
	o.r.agent.KBID = kbID
	set, _, err := BuildToolset(o.r.svc.kbSource.KBToolDefs(o.r.ctx), nil, nil, model.ChannelApp, o.r.svc.deps.Config.MaxTools)
	if err != nil {
		panic(err) // the static KB defs always build
	}
	o.r.toolset = set // prepare builds it; this seam skips prepare
	parts := make([]*ai.Part, len(requests))
	for i, request := range requests {
		parts[i] = ai.NewToolRequestPart(request)
	}
	responses, _ := o.r.runTools(parts)
	return responses
}
