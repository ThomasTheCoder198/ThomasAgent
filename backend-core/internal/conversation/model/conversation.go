package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	// MessagesPerTurn: one user message and one answer make a turn (ruling A2-15).
	MessagesPerTurn = 2

	FieldTitle = "title"
	// TitleMaxRunes bounds a title set by rename; the runtime's own titles use CORE_CHAT_TITLE_MAX_RUNES (M2b).
	TitleMaxRunes = 200
	// LineKB is the tool-source line of the ragx KB tools (frontend components/lines.ts).
	LineKB = "kb"
)

// Channels a conversation can live on (conversations.channel); chat/model.Channel is built from them.
const (
	ChannelApp    = "app"
	ChannelWidget = "widget"
	ChannelMCP    = "mcp"
)

// Conversation has exactly one owner: UserID for the app channel, VisitorID (with WidgetID) for the widget channel,
// MCPKeyID for the mcp channel.
type Conversation struct {
	ID                uuid.UUID
	AgentID           uuid.UUID
	UserID            uuid.UUID
	Channel           string
	WidgetID          *uuid.UUID
	VisitorID         string
	MCPKeyID          *uuid.UUID
	Title             string
	Summary           string
	SummaryThroughSeq int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Message is one AI SDK UIMessage. Parts and Metadata are stored and returned verbatim (R6).
type Message struct {
	ID        string
	Role      string
	Seq       int64
	Parts     json.RawMessage
	Metadata  json.RawMessage
	CreatedAt time.Time
}

// History is what a run needs to rebuild the model input: the conversation row and its latest messages, oldest first.
type History struct {
	Conversation Conversation
	Messages     []Message
	// PeakInputTokens is the largest input of a model step in the latest finished run (0 when none); the M2b
	// compaction trigger (B2-5) compares it with the context window (index amendment 10).
	PeakInputTokens int64
}

// Sources are the public names of a conversation's channel in responses: the app channel is "platform".
const (
	SourcePlatform = "platform"
	SourceWidget   = "widget"
	SourceMCP      = "mcp"
)

// SourceOf names the channel for a response; an unknown channel is reported as the platform, the only one with a user.
func SourceOf(channel string) string {
	switch channel {
	case ChannelWidget:
		return SourceWidget
	case ChannelMCP:
		return SourceMCP
	default:
		return SourcePlatform
	}
}

// ListScope says whose conversations a list returns. It comes from the caller's permissions, never from the request:
// the caller's own only, or every one the caller may read (the platform admin and a holder of conversations.read).
type ListScope int

const (
	ScopeOwn ListScope = iota
	ScopeReadable
)

// Creator is the user who created a conversation, for labelling read-only ones.
type Creator struct {
	UserID      uuid.UUID
	DisplayName string
}

type ConversationSummary struct {
	ID        uuid.UUID
	Title     string
	AgentID   uuid.UUID
	Lines     []string
	UpdatedAt time.Time
	Source    string
	// CreatedBy is nil for a widget or MCP conversation: they have no user.
	CreatedBy *Creator
}

type ScopeAgent struct {
	ID   uuid.UUID
	Name string
}

type ScopeKB struct {
	ID      uuid.UUID
	Name    string
	Missing bool
}

type ToolSource struct {
	Line string
	Name string
}

// Scope is the index's ChatScope.
type Scope struct {
	Agent       ScopeAgent
	KB          ScopeKB
	ToolSources []ToolSource
}

type ConversationDetail struct {
	ID       uuid.UUID
	Title    string
	AgentID  uuid.UUID
	Scope    Scope
	Messages []Message
	// LastRun is the conversation's latest run, nil when it has none (W7).
	LastRun   *RunSummary
	Source    string
	CreatedBy *Creator
}

// HideUnseen turns what the user cannot see into NOT_FOUND; an outage stays an outage, never a 404.
func HideUnseen(err error) error {
	switch errors.CodeOf(err) {
	case errors.CodeRunNotActive, errors.CodeConversationNotFound:
		return errors.ErrNotFound
	default:
		return errors.Normalize(err)
	}
}
