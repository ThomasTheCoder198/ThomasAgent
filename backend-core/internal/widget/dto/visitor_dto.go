package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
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

func NewVisitorResponses(items []model.Visitor) []VisitorResponse {
	result := make([]VisitorResponse, 0, len(items))
	for _, v := range items {
		result = append(result, VisitorResponse{ID: v.ID, Name: v.Name, Email: v.Email, CreatedAt: v.CreatedAt, LastSeenAt: v.LastSeenAt, ConversationCount: v.ConversationCount, SpendUSD: v.SpendUSD})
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
func NewPublicMessageResponses(messages []convmodel.Message) []VisitorMessageResponse {
	result := NewVisitorMessageResponses(messages)
	for i := range result {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(result[i].Parts, &parts)
		safe := make([]map[string]string, 0, len(parts))
		for _, part := range parts {
			if part.Type == "text" {
				safe = append(safe, map[string]string{"type": "text", "text": part.Text})
			}
		}
		result[i].Parts, _ = json.Marshal(safe)
		result[i].Metadata = json.RawMessage(`{}`)
	}
	return result
}
func NewPublicTranscriptResponse(transcript model.VisitorTranscript) VisitorTranscriptResponse {
	return VisitorTranscriptResponse{VisitorConversationResponse: newVisitorConversationResponse(transcript.Conversation), Messages: NewPublicMessageResponses(transcript.Messages)}
}
