package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type VisitorResponse struct {
	ID                string    `json:"id"`
	Name              *string   `json:"name,omitempty"`
	Email             *string   `json:"email,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	LastSeenAt        time.Time `json:"lastSeenAt"`
	ConversationCount int       `json:"conversationCount"`
	// SpendUSD is what the visitor consumed: omitted for a member without usage.read (RBAC D12).
	SpendUSD costmask.Cost `json:"spendUsd,omitzero"`
}

func NewVisitorResponses(items []model.Visitor, seeMoney bool) []VisitorResponse {
	result := make([]VisitorResponse, 0, len(items))
	for _, v := range items {
		result = append(result, VisitorResponse{ID: v.ID, Name: v.Name, Email: v.Email, CreatedAt: v.CreatedAt, LastSeenAt: v.LastSeenAt, ConversationCount: v.ConversationCount, SpendUSD: costmask.Amount(v.SpendUSD, seeMoney)})
	}
	return result
}

type VisitorConversationResponse struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func NewVisitorConversationResponses(items []model.VisitorConversation) []VisitorConversationResponse {
	result := make([]VisitorConversationResponse, 0, len(items))
	for _, c := range items {
		result = append(result, newVisitorConversationResponse(c))
	}
	return result
}
func newVisitorConversationResponse(c model.VisitorConversation) VisitorConversationResponse {
	return VisitorConversationResponse{ID: c.ID, Title: c.Title, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

type VisitorMessageResponse struct {
	ID        string          `json:"id"`
	Role      string          `json:"role"`
	Parts     json.RawMessage `json:"parts"`
	Metadata  json.RawMessage `json:"metadata"`
	CreatedAt time.Time       `json:"createdAt"`
}
type VisitorTranscriptResponse struct {
	VisitorConversationResponse
	Messages []VisitorMessageResponse `json:"messages"`
}

func NewVisitorTranscriptResponse(t model.VisitorTranscript) VisitorTranscriptResponse {
	result := VisitorTranscriptResponse{VisitorConversationResponse: newVisitorConversationResponse(t.Conversation), Messages: make([]VisitorMessageResponse, 0, len(t.Messages))}
	for _, m := range t.Messages {
		result.Messages = append(result.Messages, VisitorMessageResponse{ID: m.ID, Role: m.Role, Parts: m.Parts, Metadata: m.Metadata, CreatedAt: m.CreatedAt})
	}
	return result
}

func NewVisitorMessageResponses(messages []convmodel.Message) []VisitorMessageResponse {
	result := make([]VisitorMessageResponse, 0, len(messages))
	for _, m := range messages {
		result = append(result, VisitorMessageResponse{ID: m.ID, Role: m.Role, Parts: m.Parts, Metadata: m.Metadata, CreatedAt: m.CreatedAt})
	}
	return result
}
func NewPublicMessageResponses(messages []convmodel.Message, visibility ...model.CitationVisibility) []VisitorMessageResponse {
	mode := model.CitationSnippet
	if len(visibility) > 0 {
		mode = visibility[0]
	}
	return NewVisitorMessageResponses(model.FilterMessages(messages, mode))
}
func NewPublicTranscriptResponse(transcript model.VisitorTranscript) VisitorTranscriptResponse {
	return VisitorTranscriptResponse{VisitorConversationResponse: newVisitorConversationResponse(transcript.Conversation), Messages: NewPublicMessageResponses(transcript.Messages, transcript.CitationVisibility)}
}

// SourcePreviewResponse is the viewer's evidence preview: ragx's blocks of the file and the blocks the answer cited.
type SourcePreviewResponse struct {
	FileID              uuid.UUID           `json:"fileId"`
	Version             int                 `json:"version"`
	PageCount           *int                `json:"pageCount"`
	Blocks              []ragx.PreviewBlock `json:"blocks"`
	HighlightedBlockIDs []string            `json:"highlightedBlockIds"`
}

func NewSourcePreviewResponse(p model.SourcePreview) SourcePreviewResponse {
	highlighted := p.BlockIDs
	if highlighted == nil {
		highlighted = []string{}
	}
	blocks := p.Preview.Blocks
	if blocks == nil {
		blocks = []ragx.PreviewBlock{}
	}
	return SourcePreviewResponse{FileID: p.Preview.FileId, Version: p.Preview.Version, PageCount: p.Preview.PageCount, Blocks: blocks, HighlightedBlockIDs: highlighted}
}
