package service

import (
	"context"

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
