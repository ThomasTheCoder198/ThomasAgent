package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type VisitorResponse struct {
	ID                string    `json:"id"`
	Name              *string   `json:"name,omitempty"`
	Email             *string   `json:"email,omitempty"`
	CreatedAt         time.Time `json:"createdAt"`
	LastSeenAt        time.Time `json:"lastSeenAt"`
	ConversationCount int       `json:"conversationCount"`
	SpendUSD          float64   `json:"spendUsd"`
}
type VisitorsResponse struct {
	Items      []VisitorResponse `json:"items"`
	NextCursor *string           `json:"nextCursor"`
}

func NewVisitorsResponse(page model.VisitorPage) VisitorsResponse {
	result := VisitorsResponse{Items: make([]VisitorResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, v := range page.Items {
		result.Items = append(result.Items, VisitorResponse{ID: v.ID, Name: v.Name, Email: v.Email, CreatedAt: v.CreatedAt, LastSeenAt: v.LastSeenAt, ConversationCount: v.ConversationCount, SpendUSD: v.SpendUSD})
	}
	return result
}

type VisitorConversationsResponse struct {
	Items []VisitorConversationResponse `json:"items"`
}
type VisitorConversationResponse struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func NewVisitorConversationsResponse(items []model.VisitorConversation) VisitorConversationsResponse {
	result := VisitorConversationsResponse{Items: make([]VisitorConversationResponse, 0, len(items))}
	for _, c := range items {
		result.Items = append(result.Items, newVisitorConversationResponse(c))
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
