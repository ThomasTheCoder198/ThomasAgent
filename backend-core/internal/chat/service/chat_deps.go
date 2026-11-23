package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

// ChatChecks are the pre-run checks of RunService (the consumer declares them, rule 2).
type ChatChecks interface {
	Validate(req model.ChatRequest) error
	// CheckBudget refuses a new run once today's spend has reached the daily cap (BUDGET_DAILY_EXCEEDED, D1).
	CheckBudget(ctx context.Context) error
	CheckModel(ctx context.Context, agentID uuid.UUID, requestedModelID *uuid.UUID) error
	// CheckImages refuses a submit whose images nothing can read: ATTACHMENT_VISION_UNAVAILABLE (M5 R8).
	CheckImages(ctx context.Context, agentID uuid.UUID, requestedModelID *uuid.UUID, files []model.FilePart) error
}

// AttachmentGate checks the files a message names before its run exists (M5 R1); attachment AttachmentResolver
// satisfies it. It refuses a file that is not the caller's, not in this conversation, or not ready, and returns, in the
// order of parts, what core stored about each file (name and media type): the submit continues with those, never with
// the client's claims.
type AttachmentGate interface {
	CheckForSend(ctx context.Context, conversationID uuid.UUID, parts []model.FilePart) ([]model.FilePart, error)
}

// ChatStarter is the API side of conversationservice.ChatStore: the conversation, the run and the user's view of it.
type ChatStarter interface {
	EnsureConversation(ctx context.Context, id, agentID uuid.UUID, userID uuid.UUID) (convmodel.Conversation, bool, error)
	LoadHistory(ctx context.Context, conversationID uuid.UUID, turns int, excludeMessageID string) (convmodel.History, error)
	BeginRun(ctx context.Context, in convmodel.BeginRunInput) (convmodel.Run, string, error)
	// ParkedRun is the read-only pre-check of a continuation: the run waiting on the assistant message and the
	// conversation it belongs to (TOOL_APPROVAL_CLOSED when none waits, CONVERSATION_NOT_FOUND when it is not the user's).
	ParkedRun(ctx context.Context, conversationID uuid.UUID, assistantMessageID string) (convmodel.Run, convmodel.Conversation, error)
	// BeginContinuation consumes the decisions and begins the continuation run in one transaction.
	BeginContinuation(ctx context.Context, in convmodel.BeginContinuationInput) (convmodel.Run, string, error)
	RunStatus(ctx context.Context, runID uuid.UUID) (convmodel.Run, error)
	// CancelParkedRun ends a run parked on an approval (Stop, R5): no worker listens to it, so the store writes the end.
	// RUN_NOT_ACTIVE means the run stopped waiting meanwhile (a consume, a new message or the expiry sweep).
	CancelParkedRun(ctx context.Context, runID uuid.UUID) (convmodel.Run, error)
}

// JobPublisher moves one outbox row to its Redis Stream at once (jobs.OutboxRelay.PublishOne), so a run starts
// without waiting for the relay's next poll.
type JobPublisher interface {
	PublishOne(ctx context.Context, id string) error
}

// StreamFollower reads a run's events as the worker writes them (runstream.Reader.Follow).
type StreamFollower interface {
	Follow(ctx context.Context, runID uuid.UUID, deadline time.Time, onEvent func(model.Event) error) (runstream.Outcome, error)
}

// RunStopper asks the worker that runs a run to stop it, on any replica (control.Bus.Stop).
type RunStopper interface {
	Stop(ctx context.Context, runID uuid.UUID, until time.Time) error
}
