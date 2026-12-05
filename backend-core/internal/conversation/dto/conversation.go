package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
)

type RenameConversationRequest struct {
	Title string `json:"title"`
}

// CreatorResponse names the user who created a conversation.
type CreatorResponse struct {
	UserID      uuid.UUID `json:"userId"`
	DisplayName string    `json:"displayName"`
}

// newCreatorResponse keeps the key's null: a widget or MCP conversation has no creating user.
func newCreatorResponse(c *model.Creator) *CreatorResponse {
	if c == nil {
		return nil
	}
	return &CreatorResponse{UserID: c.UserID, DisplayName: c.DisplayName}
}

type ConversationSummaryResponse struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	AgentID   uuid.UUID `json:"agentId"`
	Lines     []string  `json:"lines"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Source is platform, widget or mcp; CreatedBy has no omitempty because null means "no user created it".
	Source    string           `json:"source"`
	CreatedBy *CreatorResponse `json:"createdBy"`
}

func NewConversationSummaryResponses(list []model.ConversationSummary) []ConversationSummaryResponse {
	out := make([]ConversationSummaryResponse, 0, len(list))
	for _, c := range list {
		out = append(out, ConversationSummaryResponse{ID: c.ID, Title: c.Title, AgentID: c.AgentID, Lines: c.Lines, UpdatedAt: c.UpdatedAt,
			Source: c.Source, CreatedBy: newCreatorResponse(c.CreatedBy)})
	}
	return out
}

type ScopeAgentResponse struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type ScopeKBResponse struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Missing bool      `json:"missing"`
}

type ToolSourceResponse struct {
	Line string `json:"line"`
	Name string `json:"name"`
}

// ChatScopeResponse is the index's ChatScope.
type ChatScopeResponse struct {
	Agent       ScopeAgentResponse   `json:"agent"`
	KB          ScopeKBResponse      `json:"kb"`
	ToolSources []ToolSourceResponse `json:"toolSources"`
}

func NewChatScopeResponse(scope model.Scope) ChatScopeResponse {
	sources := make([]ToolSourceResponse, 0, len(scope.ToolSources))
	for _, source := range scope.ToolSources {
		sources = append(sources, ToolSourceResponse(source))
	}
	return ChatScopeResponse{Agent: ScopeAgentResponse(scope.Agent), KB: ScopeKBResponse(scope.KB), ToolSources: sources}
}

// MessageResponse is an AI SDK UIMessage: parts and metadata are passed through as stored (R6).
type MessageResponse struct {
	ID       string          `json:"id"`
	Role     string          `json:"role"`
	Parts    json.RawMessage `json:"parts"`
	Metadata json.RawMessage `json:"metadata"`
}

// RunSummaryResponse is the OpenAPI RunSummary.
type RunSummaryResponse struct {
	ID        uuid.UUID       `json:"id"`
	Status    model.RunStatus `json:"status"`
	ErrorCode string          `json:"errorCode"`
	RequestID string          `json:"requestId"`
	// Cost marshals null when nothing was priced, which is not the same as free; a caller without usage.read gets no key
	// at all (omitzero drops a hidden cost, RBAC D12).
	Cost costmask.Cost `json:"costUsd,omitzero"`
}

func newRunSummaryResponse(run model.RunSummary) RunSummaryResponse {
	return RunSummaryResponse{ID: run.ID, Status: run.Status, ErrorCode: run.ErrorCode, RequestID: run.RequestID,
		Cost: costmask.Mask(run.CostUSD, !run.CostHidden)}
}

type ConversationDetailResponse struct {
	ID      uuid.UUID         `json:"id"`
	Title   string            `json:"title"`
	AgentID uuid.UUID         `json:"agentId"`
	Scope   ChatScopeResponse `json:"scope"`
	// LastRun has no omitempty: the schema requires the key and null means "no run yet".
	LastRun   *RunSummaryResponse `json:"lastRun"`
	Messages  []MessageResponse   `json:"messages"`
	Source    string              `json:"source"`
	CreatedBy *CreatorResponse    `json:"createdBy"`
}

func NewConversationDetailResponse(d model.ConversationDetail) ConversationDetailResponse {
	messages := make([]MessageResponse, 0, len(d.Messages))
	for _, m := range d.Messages {
		messages = append(messages, MessageResponse{ID: m.ID, Role: m.Role, Parts: m.Parts, Metadata: m.Metadata})
	}
	var lastRun *RunSummaryResponse
	if d.LastRun != nil {
		summary := newRunSummaryResponse(*d.LastRun)
		lastRun = &summary
	}
	return ConversationDetailResponse{ID: d.ID, Title: d.Title, AgentID: d.AgentID, Scope: NewChatScopeResponse(d.Scope), LastRun: lastRun, Messages: messages,
		Source: d.Source, CreatedBy: newCreatorResponse(d.CreatedBy)}
}

func NewMessageResponses(messages []model.Message) []MessageResponse {
	result := make([]MessageResponse, 0, len(messages))
	for _, message := range messages {
		result = append(result, MessageResponse{ID: message.ID, Role: message.Role, Parts: message.Parts, Metadata: message.Metadata})
	}
	return result
}
