// Package dto holds the chat HTTP shapes (contracts/openapi/core.v1.yaml ChatRequest, RunStopAccepted, SteerRequest, SteerAccepted).
package dto

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	attachmentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	partTypeText = "text"
	partTypeFile = "file"
	roleUser     = "user"
	fieldID      = "id"
	fieldMessage = "message"
	fieldParts   = "message.parts"

	roleAssistant = "assistant"
	// A continuation part is a tool part the owner answered: `dynamic-tool`, or `tool-<name>` for a static tool.
	partTypeDynamicTool    = "dynamic-tool"
	partTypeToolPrefix     = "tool-"
	stateApprovalResponded = "approval-responded"
	// reasonAlwaysAllow is the reason the "Luôn cho phép" button sends with an approval (frontend ALWAYS_ALLOW_REASON).
	reasonAlwaysAllow = "always-allow"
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

// UIPart reads only what ToModel uses: type and text of any part, and toolCallId, state and approval of a tool part a
// continuation carries. Its own decoder ignores the other keys, because httpx.DecodeJSON rejects unknown fields on the
// whole body and a file part has url and mediaType. It never reads a tool part's `input` or `output`: the browser's copy
// of a parked call is ignored, the App only ever receives the input the run parked with (R3). A user message may carry
// text parts and file parts whose url is an `attachment:<uuid>` reference (M5 R7); nothing else passes ToModel.
type UIPart struct {
	Type       string
	Text       string
	ToolCallID string
	State      string
	Approval   *UIApproval
	URL        string
	MediaType  string
	Filename   string
}

// UIApproval is the owner's answer on a tool part. Approved is a pointer so a body that leaves it out is told apart
// from a denial: a missing decision is never a deny (S2).
type UIApproval struct {
	ID       string `json:"id"`
	Approved *bool  `json:"approved"`
	Reason   string `json:"reason"`
}

func (p *UIPart) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if err := json.Unmarshal(fields["type"], &p.Type); err != nil {
		return err
	}
	targets := map[string]any{"text": &p.Text, "toolCallId": &p.ToolCallID, "state": &p.State, "approval": &p.Approval,
		"url": &p.URL, "mediaType": &p.MediaType, "filename": &p.Filename}
	for key, target := range targets {
		if value, ok := fields[key]; ok {
			if err := json.Unmarshal(value, target); err != nil {
				return err
			}
		}
	}
	return nil
}

type storedTextPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// storedFilePart is the AI SDK FileUIPart of an attachment: only the reference is stored, never the file's text.
type storedFilePart struct {
	Type      string `json:"type"`
	MediaType string `json:"mediaType"`
	Filename  string `json:"filename"`
	URL       string `json:"url"`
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
	if r.Message != nil && r.Message.Role == roleAssistant {
		continuation, err := r.continuation()
		if err != nil {
			return model.ChatRequest{}, err
		}
		out.Continuation = continuation
		return out, nil
	}
	message, err := r.userMessage()
	if err != nil {
		return model.ChatRequest{}, err
	}
	out.Message = message
	return out, nil
}

// userMessage is the newest user message of a submit: its text parts joined and stored as one plain text part.
func (r ChatRequest) userMessage() (model.UserMessage, error) {
	return r.Message.UserMessage()
}

// UserMessage reads the user message of a submit (the widget body carries the same UIMessage): a nil message or another
// role is invalid, every part is text or an attachment reference, and the stored parts are rebuilt from what was read.
func (m *UIMessage) UserMessage() (model.UserMessage, error) {
	if m == nil || m.Role != roleUser {
		return model.UserMessage{}, errors.FieldError(fieldMessage, errors.FieldCodeInvalid)
	}
	var text strings.Builder
	var files []model.FilePart
	var stored []any
	for _, part := range m.Parts {
		switch part.Type {
		case partTypeText:
			text.WriteString(part.Text)
		case partTypeFile:
			file, err := part.attachmentRef()
			if err != nil {
				return model.UserMessage{}, err
			}
			files = append(files, file)
			stored = append(stored, storedFilePart{Type: partTypeFile, MediaType: file.MediaType, Filename: file.Name, URL: attachmentmodel.URLScheme + file.AttachmentID.String()})
		default:
			return model.UserMessage{}, errors.FieldError(fieldParts, errors.FieldCodeInvalid)
		}
	}
	parts, err := json.Marshal(append([]any{storedTextPart{Type: partTypeText, Text: text.String()}}, stored...))
	if err != nil {
		return model.UserMessage{}, errors.ErrInternalError.WithCause(err)
	}
	return model.UserMessage{ID: m.ID, Text: text.String(), Parts: parts, Files: files}, nil
}

// attachmentRef reads a file part: its url must be `attachment:<uuid>`. A web or data URL is never accepted, so no
// client-supplied location can reach a prompt or a provider.
func (p UIPart) attachmentRef() (model.FilePart, error) {
	invalid := errors.FieldError(fieldParts, errors.FieldCodeInvalid)
	reference, ok := strings.CutPrefix(p.URL, attachmentmodel.URLScheme)
	if !ok {
		return model.FilePart{}, invalid
	}
	id, err := uuid.Parse(reference)
	if err != nil || id == uuid.Nil {
		return model.FilePart{}, invalid
	}
	return model.FilePart{AttachmentID: id, Name: p.Filename, MediaType: p.MediaType}, nil
}

// continuation reads the decisions of an assistant message the browser posts back (R3): the tool parts in state
// `approval-responded`. Every violation is one VALIDATION_FAILED on message.parts, and a decision is never guessed.
func (r ChatRequest) continuation() (*model.Continuation, error) {
	invalid := errors.FieldError(fieldParts, errors.FieldCodeInvalid)
	if r.Message.ID == "" || r.Message.ID != r.MessageID {
		return nil, invalid
	}
	decisions, ok := r.Message.decisions()
	if !ok || len(decisions) == 0 {
		return nil, invalid
	}
	return &model.Continuation{AssistantMessageID: r.Message.ID, Decisions: decisions}, nil
}

// decisions are the answered tool parts of the message; ok=false when one is malformed or an approval id or tool call
// id appears twice.
func (m UIMessage) decisions() ([]approvalmodel.Decision, bool) {
	var decisions []approvalmodel.Decision
	approvals, calls := map[string]struct{}{}, map[string]struct{}{}
	for _, part := range m.Parts {
		if part.State != stateApprovalResponded || (part.Type != partTypeDynamicTool && !strings.HasPrefix(part.Type, partTypeToolPrefix)) {
			continue
		}
		decision, ok := part.decision()
		if !ok {
			return nil, false
		}
		_, repeatedApproval := approvals[decision.ApprovalID]
		_, repeatedCall := calls[decision.ToolCallID]
		if repeatedApproval || repeatedCall {
			return nil, false
		}
		approvals[decision.ApprovalID], calls[decision.ToolCallID] = struct{}{}, struct{}{}
		decisions = append(decisions, decision)
	}
	return decisions, true
}

// decision is one answered tool part; ok=false when it lacks an approval id, a call id or the verdict, or asks for
// "always allow" on a denial.
func (p UIPart) decision() (approvalmodel.Decision, bool) {
	if p.Approval == nil || p.Approval.ID == "" || p.ToolCallID == "" || p.Approval.Approved == nil {
		return approvalmodel.Decision{}, false
	}
	always := p.Approval.Reason == reasonAlwaysAllow
	if always && !*p.Approval.Approved {
		return approvalmodel.Decision{}, false
	}
	return approvalmodel.Decision{ApprovalID: p.Approval.ID, ToolCallID: p.ToolCallID, Approved: *p.Approval.Approved, Always: always}, true
}

// RunStopAccepted is the body of POST /runs/{runId}/stop: the run and the status its row has once the call returns.
type RunStopAccepted struct {
	RunID  uuid.UUID `json:"runId"`
	Status string    `json:"status"`
}
