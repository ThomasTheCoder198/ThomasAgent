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

	PartStateApprovalRequested = "approval-requested"
	PartStateApprovalResponded = "approval-responded"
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
