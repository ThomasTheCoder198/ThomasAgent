package model

import (
	"bytes"
	"encoding/json"
	"fmt"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
)

// Keys and states of a stored dynamic-tool part (the AI SDK UIMessage shape the browser sends back).
const (
	partKeyState    = "state"
	partKeyApproval = "approval"
	partKeyID       = "id"
	partKeyApproved = "approved"
	partKeyReason   = "reason"

	PartStateApprovalRequested = "approval-requested"
	PartStateApprovalResponded = "approval-responded"
	PartStateOutputDenied      = "output-denied"
)

// Why a parked call's approval closed without the owner's answer (M3a R4, R5). The reason is stored on the part, so a
// reload and the history the model reads can tell a timeout from a Stop from a new message.
const (
	CloseReasonExpired    = "expired"
	CloseReasonStopped    = "stopped"
	CloseReasonSuperseded = "superseded"
)

// RespondApprovalParts rewrites the stored parts of a parked assistant message once its approvals are consumed: each
// `approval-requested` part whose approval id has a decision becomes `approval-responded` with `approval.approved`. The
// reason of the request (always-allow) is not stored: the policy change shows on the Tools page. Parts that are not
// waiting for a decision pass through untouched, with numbers kept exactly as stored.
func RespondApprovalParts(parts json.RawMessage, decisions []approvalmodel.Decision) (json.RawMessage, error) {
	byApproval := make(map[string]bool, len(decisions))
	for _, d := range decisions {
		byApproval[d.ApprovalID] = d.Approved
	}
	var list []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(parts))
	decoder.UseNumber() // an App's output number survives the rewrite exactly
	if err := decoder.Decode(&list); err != nil {
		return nil, fmt.Errorf("decode stored parts: %w", err)
	}
	for _, part := range list {
		if part[partKeyState] != PartStateApprovalRequested {
			continue
		}
		approval, ok := part[partKeyApproval].(map[string]any)
		if !ok {
			continue
		}
		id, _ := approval[partKeyID].(string)
		approved, decided := byApproval[id]
		if !decided {
			continue
		}
		part[partKeyState] = PartStateApprovalResponded
		part[partKeyApproval] = map[string]any{partKeyID: id, partKeyApproved: approved}
	}
	return json.Marshal(list)
}

// CloseApprovalParts rewrites the stored parts of a parked assistant message whose approvals closed without an answer
// (expiry, Stop, a new message): each `approval-requested` part becomes `output-denied` with `approval.approved=false`
// and the reason. Every other part, including one the owner already answered, passes through untouched, with numbers
// kept exactly as stored. It lives here, not in chat/uistream, because ChatStore calls it inside its transactions and
// conversation must not import chat.
func CloseApprovalParts(parts json.RawMessage, reason string) (json.RawMessage, error) {
	var list []map[string]any
	decoder := json.NewDecoder(bytes.NewReader(parts))
	decoder.UseNumber()
	if err := decoder.Decode(&list); err != nil {
		return nil, fmt.Errorf("decode stored parts: %w", err)
	}
	for _, part := range list {
		if part[partKeyState] != PartStateApprovalRequested {
			continue
		}
		approval, ok := part[partKeyApproval].(map[string]any)
		if !ok {
			approval = map[string]any{}
		}
		approval[partKeyApproved] = false
		approval[partKeyReason] = reason
		part[partKeyState] = PartStateOutputDenied
		part[partKeyApproval] = approval
	}
	return json.Marshal(list)
}
