// Package dto holds the chat HTTP shapes (contracts/openapi/core.v1.yaml ChatRequest, RunStopAccepted, SteerRequest, SteerAccepted).
package dto

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	partTypeText = "text"
	roleUser     = "user"
	fieldID      = "id"
	fieldMessage = "message"
	fieldParts   = "message.parts"
)

// ChatRequest is what the custom transport sends: only the newest message, never the history (index).
type ChatRequest struct {
	ID        uuid.UUID  `json:"id"`
	AgentID   *uuid.UUID `json:"agentId,omitempty"`
	Trigger   string     `json:"trigger"`
	MessageID string     `json:"messageId,omitempty"`
	Message   *UIMessage `json:"message,omitempty"`
	ModelID   *uuid.UUID `json:"modelId,omitempty"`
}

type UIMessage struct {
	ID       string          `json:"id"`
	Role     string          `json:"role"`
	Parts    []UIPart        `json:"parts"`
	Metadata json.RawMessage `json:"metadata,omitempty"`
}

// UIPart reads only type and text of any part the SDK may send. Its own decoder ignores the other keys, because
// httpx.DecodeJSON rejects unknown fields on the whole body and a file part has url and mediaType. Only text parts
// pass ToModel until attachments (M5).
type UIPart struct {
	Type string
	Text string
}

func (p *UIPart) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if err := json.Unmarshal(fields["type"], &p.Type); err != nil {
		return err
	}
	if text, ok := fields["text"]; ok {
		return json.Unmarshal(text, &p.Text)
	}
	return nil
}

type storedTextPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ToModel validates the shape and stores user parts as plain text parts, so client JSON never reaches the
// database verbatim.
func (r ChatRequest) ToModel(userID uuid.UUID, lang errors.Lang) (model.ChatRequest, error) {
	if r.ID == uuid.Nil {
		return model.ChatRequest{}, errors.FieldError(fieldID, errors.FieldCodeRequired)
	}
	out := model.ChatRequest{
		ConversationID: r.ID, AgentID: r.AgentID, Trigger: model.Trigger(r.Trigger), MessageID: r.MessageID,
		ModelID: r.ModelID, UserID: userID, Lang: lang,
	}
	if out.Trigger != model.TriggerSubmit {
		return out, nil
	}
	if r.Message == nil || r.Message.Role != roleUser {
		return model.ChatRequest{}, errors.FieldError(fieldMessage, errors.FieldCodeInvalid)
	}
	var text strings.Builder
	for _, part := range r.Message.Parts {
		if part.Type != partTypeText {
			return model.ChatRequest{}, errors.FieldError(fieldParts, errors.FieldCodeInvalid)
		}
		text.WriteString(part.Text)
	}
	parts, err := json.Marshal([]storedTextPart{{Type: partTypeText, Text: text.String()}})
	if err != nil {
		return model.ChatRequest{}, errors.ErrInternalError.WithCause(err)
	}
	out.Message = model.UserMessage{ID: r.Message.ID, Text: text.String(), Parts: parts}
	return out, nil
}

// RunStopAccepted is the body of POST /runs/{runId}/stop: the run and the status its row has once the call returns.
type RunStopAccepted struct {
	RunID  uuid.UUID `json:"runId"`
	Status string    `json:"status"`
}
