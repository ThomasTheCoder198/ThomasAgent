package model

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

// ToolUpdate is the operator's PATCH of one tool; a nil field is left as it is. Reviewed confirms a changed MCP or
// Composio tool (R6).
type ToolUpdate struct {
	Policy   *Policy
	Public   *bool
	Reviewed *bool
}

// SourceKind is tool_sources.kind: which kind of source owns a tool.
type SourceKind string

const (
	SourceKindApp      SourceKind = "app"
	SourceKindMCP      SourceKind = "mcp"
	SourceKindComposio SourceKind = "composio"
)

// External reports a source that lists its own tools (MCP, Composio), as opposed to an App's manifest.
func (k SourceKind) External() bool { return k == SourceKindMCP || k == SourceKindComposio }

// ExternalToolRow is a stored MCP or Composio tool with the definition the server last listed (R2). Description,
// InputSchema and Annotations are the server's words, kept to show the operator what changed and to offer the tool.
// ServerID and ServerSlug name the MCP server behind the source (empty for Composio).
type ExternalToolRow struct {
	Tool
	Description string
	InputSchema json.RawMessage
	Annotations json.RawMessage
	ServerID    uuid.UUID
	ServerSlug  string
}

// OfferedAppTool is one tool an Agent may offer the model: enabled for the Agent, its app live and active, its
// policy not off, and its name present in the active version. Tool is that version's definition.
type OfferedAppTool struct {
	AppID                                 uuid.UUID
	AppSlug, AppName, AppVersion, BaseURL string
	Tool                                  ToolDef
	ToolID                                uuid.UUID
	Policy                                Policy
	OperatorPublic                        bool
}

// OfferedExternalTool is one MCP (or Composio) tool an Agent may offer the model: enabled for the Agent, its server
// live, its policy not off, not waiting for review and still in the server's last listing (R6, R18). Name is the
// server's own name (what tools/call sends); ModelName is what the model sees (R3). InputSchema is the stored schema.
// SiblingNames is every tool name of the same server, listed or not, so the service can name a collision exactly as the
// operator's tool list does; it is cleared once ModelName is set.
type OfferedExternalTool struct {
	ToolID, SourceID, ServerID                           uuid.UUID
	Kind                                                 SourceKind
	ServerSlug, ServerName, Name, ModelName, Description string
	InputSchema                                          json.RawMessage
	Policy                                               Policy
	SiblingNames                                         []string
	// Toolkits are the toolkits the org enabled on its Composio connection (empty for MCP): audit rows of a Composio call
	// name them (R17). A Composio tool has no server row: ServerID is its source id, ServerSlug "composio".
	Toolkits []string
}

// ToolSourceRef names the live App, MCP server or Composio connection behind a tool row: what an audit row of a call that
// never ran still has to say (R20). Kind is app, mcp or composio; AppVersion is the active version at the time of the read, ToolName the tool's own
// name (the manifest name, or the name the server declares).
type ToolSourceRef struct {
	Kind       SourceKind
	AppID      uuid.UUID
	AppVersion string
	ServerID   uuid.UUID
	ServerSlug string
	ToolName   string
	// Toolkits are the org's enabled Composio toolkits (Kind composio only).
	Toolkits []string
}

// SourceState says whether a tool source of the tenant still has a live app behind it.
type SourceState struct {
	SourceID uuid.UUID
	Live     bool
}

// AgentSources is what an Agent has enabled: the source ids, the tools they add up to together with the KB tools
// (ToolCount), and the cap that sum is held to (MaxTools).
type AgentSources struct {
	SourceIDs []uuid.UUID
	ToolCount int
	MaxTools  int
}

// ToolCallQuery filters the tool-call history and says which page to read.
type ToolCallQuery struct {
	AppID  *uuid.UUID
	Params pagination.Params
}

// ToolCallRow is one audited tool call (R20), metadata only: never the input or the output.
type ToolCallRow struct {
	ID                                                               uuid.UUID
	At                                                               time.Time
	Tool, Status, ErrorCode, Source, AppVersion, ApprovalID, Channel string
	DurationMS                                                       int64
	RunID                                                            *uuid.UUID
}

// ToolCallPosition is where a page ends: the next page holds the rows strictly older than (At, ID).
type ToolCallPosition struct {
	At time.Time
	ID uuid.UUID
}
