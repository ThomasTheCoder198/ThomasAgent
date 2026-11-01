package service

import (
	"encoding/json"
	"strings"

	"github.com/firebase/genkit/go/ai"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	uiPartText        = "text"
	uiPartSteer       = "data-steer"
	uiPartDynamicTool = "dynamic-tool"

	// toolResponseReason tells the model why a denied call never ran (expired, stopped, superseded); an owner's own
	// denial stores no reason, so the key is left out then.
	toolResponseReason = "reason"
)

type uiPart struct {
	Type       string          `json:"type"`
	Text       string          `json:"text"`
	Data       json.RawMessage `json:"data"`
	ToolCallID string          `json:"toolCallId"`
	ToolName   string          `json:"toolName"`
	State      string          `json:"state"`
	Input      json.RawMessage `json:"input"`
	Approval   struct {
		Reason string `json:"reason"`
	} `json:"approval"`
}

type steerPartData struct {
	Text string `json:"text"`
}

// deniedCall is a stored tool part whose approval closed without the call running: the owner said no, or the approval
// expired or was cut off by a Stop or a new message.
type deniedCall struct {
	callID, name, reason string
	input                any
}

// storedMessage is what the model reads of one stored message: its text, the steers a user sent while it ran, and the
// tool calls that were denied.
type storedMessage struct {
	text   string
	steers []string
	denied []deniedCall
}

// initialMessages rebuilds the model's view of the conversation from stored UI parts (index: Go rebuilds history
// from the DB). Turns already folded into the summary are left out; the summary rides in the system prompt.
func (r *run) initialMessages() []*ai.Message {
	var out []*ai.Message
	for _, m := range r.history.Messages {
		if r.history.Conversation.Summary != "" && m.Seq <= r.history.Conversation.SummaryThroughSeq {
			continue
		}
		stored := readStoredMessage(m.Parts)
		for _, steer := range stored.steers {
			out = append(out, ai.NewUserTextMessage(steer))
		}
		switch {
		case m.Role == roleUser:
			if stored.text != "" {
				out = append(out, ai.NewUserTextMessage(stored.text))
			}
		case len(stored.denied) > 0:
			out = append(out, deniedTurn(stored)...)
		case stored.text != "":
			out = append(out, ai.NewModelTextMessage(stored.text))
		}
	}
	return out
}

// deniedTurn is the model turn of an assistant message that holds denied calls: the text and every request in one model
// message, then one tool message with a denial per request, in the same order. A request is never left without its
// response, so a provider that checks the pairing accepts the history.
func deniedTurn(stored storedMessage) []*ai.Message {
	content := make([]*ai.Part, 0, len(stored.denied)+1)
	if stored.text != "" {
		content = append(content, ai.NewTextPart(stored.text))
	}
	responses := make([]*ai.Part, 0, len(stored.denied))
	for _, call := range stored.denied {
		request := &ai.ToolRequest{Name: call.name, Ref: call.callID, Input: call.input}
		content = append(content, ai.NewToolRequestPart(request))
		responses = append(responses, deniedResponse(request, call.reason))
	}
	return []*ai.Message{ai.NewModelMessage(content...), ai.NewMessage(ai.RoleTool, nil, responses...)}
}

// deniedResponse is the same denial the model saw live (code, message, hint), plus the reason the close stored.
func deniedResponse(request *ai.ToolRequest, reason string) *ai.Part {
	part := toolError(request, errors.ErrToolApprovalDenied, hintDenied)
	if output, ok := part.ToolResponse.Output.(map[string]string); ok && reason != "" {
		output[toolResponseReason] = reason
	}
	return part
}

// readStoredMessage reads a stored message: its text parts joined, the texts of its steer parts and its denied tool
// calls. Parts that wait for an answer (`approval-requested`, `approval-responded`) are skipped: a dangling request
// would leave the model a call without a response. A message whose parts cannot be read contributes nothing.
func readStoredMessage(raw json.RawMessage) storedMessage {
	var parts []uiPart
	if json.Unmarshal(raw, &parts) != nil {
		return storedMessage{}
	}
	var text strings.Builder
	var stored storedMessage
	for _, part := range parts {
		switch part.Type {
		case uiPartText:
			text.WriteString(part.Text)
		case uiPartSteer:
			var steer steerPartData
			if json.Unmarshal(part.Data, &steer) == nil && steer.Text != "" {
				stored.steers = append(stored.steers, steer.Text)
			}
		case uiPartDynamicTool:
			if call, ok := part.deniedCall(); ok {
				stored.denied = append(stored.denied, call)
			}
		}
	}
	stored.text = text.String()
	return stored
}

// deniedCall reads a denied tool part. A part without a call id or a name cannot be paired with a response, so it is
// left out.
func (p uiPart) deniedCall() (deniedCall, bool) {
	if p.State != convmodel.PartStateOutputDenied || p.ToolCallID == "" || p.ToolName == "" {
		return deniedCall{}, false
	}
	input := map[string]any{}
	if len(p.Input) > 0 {
		var decoded map[string]any
		if json.Unmarshal(p.Input, &decoded) == nil && decoded != nil {
			input = decoded
		}
	}
	return deniedCall{callID: p.ToolCallID, name: p.ToolName, reason: p.Approval.Reason, input: input}, true
}
