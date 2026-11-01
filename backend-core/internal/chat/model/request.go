package model

import (
	"time"

	"github.com/google/uuid"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// Channel is where a run was started. M3a runs are all ChannelApp; the widget channel exists for the toolset filter and
// the App token claim `ch` (the widget route arrives in M7).
type Channel string

const (
	ChannelApp    Channel = "app"
	ChannelWidget Channel = "widget"
)

type Trigger string

const (
	TriggerSubmit     Trigger = "submit-message"
	TriggerRegenerate Trigger = "regenerate-message"
)

// UserMessage is the newest message the browser sent: its id, its parts as sent (stored verbatim) and their text.
type UserMessage struct {
	ID    string
	Text  string
	Parts []byte
}

// Continuation is the owner's answer to the approvals of a parked run: the assistant message it continues and one
// decision per approval (M3a R3). It is set instead of Message when the browser posts the assistant message back.
type Continuation struct {
	AssistantMessageID string
	Decisions          []approvalmodel.Decision
}

// ChatRequest is what the controller hands the run service; tenant comes from the context, never from here.
type ChatRequest struct {
	ConversationID uuid.UUID
	AgentID        *uuid.UUID
	Trigger        Trigger
	MessageID      string
	Message        UserMessage
	// Continuation is non-nil for a submit that carries approval decisions; Message is empty then.
	Continuation *Continuation
	ModelID      *uuid.UUID
	UserID       uuid.UUID
	Lang         errors.Lang
}

// StartedRun is what the chat endpoint learns when a run has begun: enough to relay its stream and to end the relay
// without a terminal event (RelayEnd). DeadlineAt is the run's deadline; the relay window adds the finish timeout.
type StartedRun struct {
	RunID              uuid.UUID
	AssistantMessageID string
	DeadlineAt         time.Time
}
