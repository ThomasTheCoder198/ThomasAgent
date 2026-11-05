package dto

import (
	"github.com/google/uuid"

	chatdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/dto"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
)

// ChatRequest is the body of POST /public/v1/widgets/{key}/chat. It has no widget, Agent, visitor, tenant or model
// field: those come from the token (R6). A missing or null conversationId starts a conversation.
type ChatRequest struct {
	ConversationID *uuid.UUID         `json:"conversationId"`
	Message        *chatdto.UIMessage `json:"message"`
}

// UserMessage is the visitor's message as plain text parts, like the app route stores a user message.
func (r ChatRequest) UserMessage() (chatmodel.UserMessage, error) { return r.Message.UserMessage() }
