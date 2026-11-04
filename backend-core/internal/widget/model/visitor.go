package model

import (
	"time"

	"github.com/google/uuid"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

type Visitor struct {
	ID, TenantID          string
	WidgetID              uuid.UUID
	Name, Email           *string
	CreatedAt, LastSeenAt time.Time
	ConversationCount     int
	SpendUSD              float64
}

type VisitorPage struct {
	Items      []Visitor
	NextCursor *string
}

type VisitorConversation struct {
	ID        uuid.UUID
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type VisitorTranscript struct {
	Conversation VisitorConversation
	Messages     []convmodel.Message
}
