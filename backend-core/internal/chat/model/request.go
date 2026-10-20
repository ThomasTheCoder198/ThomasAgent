package model

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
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

// ChatRequest is what the controller hands the run service; tenant comes from the context, never from here.
type ChatRequest struct {
	ConversationID uuid.UUID
	AgentID        *uuid.UUID
	Trigger        Trigger
	MessageID      string
	Message        UserMessage
	ModelID        *uuid.UUID
	UserID         uuid.UUID
	Lang           errors.Lang
}

// StartedRun is what the chat endpoint learns when a run has begun: enough to relay its stream and to end the relay
// without a terminal event (RelayEnd). DeadlineAt is the run's deadline; the relay window adds the finish timeout.
type StartedRun struct {
	RunID              uuid.UUID
	AssistantMessageID string
	DeadlineAt         time.Time
}
