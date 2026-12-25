package model

import (
	"time"

	"github.com/google/uuid"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// Channel is where a run was started: the signed-in app, the public widget, or an MCP client. It filters the toolset, rides in the App
// token claim `ch` and the audit row, and widens the prompt (R15).
type Channel string

const (
	ChannelApp    Channel = convmodel.ChannelApp
	ChannelWidget Channel = convmodel.ChannelWidget
	ChannelMCP    Channel = convmodel.ChannelMCP
)

type Trigger string

const (
	TriggerSubmit     Trigger = convmodel.TriggerSubmitMessage
	TriggerRegenerate Trigger = convmodel.TriggerRegenerateMessage
)

// FilePart is one attachment the user's message refers to. The part stores only the reference; the file's text is read
// when a run needs it (M5 R7).
type FilePart struct {
	AttachmentID uuid.UUID
	Name         string
	MediaType    string
}

// UserMessage is the newest message the browser sent: its id, its parts as stored and their text. Files are the
// attachments its file parts refer to, in the order the user attached them.
type UserMessage struct {
	ID    string
	Text  string
	Parts []byte
	Files []FilePart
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
	// Channel is ChannelApp (the zero value counts as app) unless the widget service sets it. WidgetID and VisitorID
	// come from the verified visitor token, never from a body; UserID is empty then and ConversationID may be nil (a new
	// conversation gets a server-made id).
	Channel   Channel
	WidgetID  *uuid.UUID
	VisitorID string
	// SessionID is the visitor token claim `sid`; the conversation is created in, and later readable only from, it.
	SessionID uuid.UUID
	// MCPKeyID is the verified MCP key of a ChannelMCP request (never a body value); UserID is empty then, AgentID
	// is the key's Agent and ConversationID may be nil.
	MCPKeyID uuid.UUID
	// MaxKeyRuns is the live-run limit of that key, checked under the key's row lock when the run begins; 0 skips it.
	MaxKeyRuns int
}

// StartedRun is what the chat endpoint learns when a run has begun: enough to relay its stream and to end the relay
// without a terminal event (RelayEnd). DeadlineAt is the run's deadline; the relay window adds the finish timeout.
type StartedRun struct {
	// ConversationID is the conversation the run belongs to; a widget request may not have known it.
	ConversationID     uuid.UUID
	RunID              uuid.UUID
	AssistantMessageID string
	DeadlineAt         time.Time
}
