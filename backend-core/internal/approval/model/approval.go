// Package model holds the approval domain's types: a tool call that waits for, or has received, the owner's decision.
package model

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// Status is where an approval stands. Only pending is open; every other value is final and never rewritten.
type Status string

const (
	StatusPending    Status = "pending"
	StatusApproved   Status = "approved"
	StatusDenied     Status = "denied"
	StatusExpired    Status = "expired"
	StatusCancelled  Status = "cancelled"
	StatusSuperseded Status = "superseded"
)

// idPrefix names an approval id on the wire (tool-approval-request chunk, approval.id of a stored part).
const idPrefix = "appr_"

// Approval is one parked `ask` call. InputSHA256 is the hash of the input the run parked with: the call that finally
// runs must carry the same one (R3).
type Approval struct {
	ID             string
	RunID          uuid.UUID
	ConversationID uuid.UUID
	ToolCallID     string
	ToolName       string
	ToolID         *uuid.UUID
	InputSHA256    string
	Status         Status
	Always         bool
	DecidedBy      *uuid.UUID
	DecidedAt      *time.Time
	ExpiresAt      time.Time
	CreatedAt      time.Time
}

// Decision is the owner's answer to one approval, as the continuation request carries it.
type Decision struct {
	ApprovalID, ToolCallID string
	Approved, Always       bool
}

// ExpiryCandidate is one run with a due approval. UserID is the conversation owner: the sweep needs it in ctx because
// the conversation lock is user-scoped (R4).
type ExpiryCandidate struct {
	TenantID                      string
	UserID, ConversationID, RunID uuid.UUID
}

// NewApprovalID is "appr_" and a v4 uuid without dashes.
func NewApprovalID() string {
	return idPrefix + strings.ReplaceAll(uuid.NewString(), "-", "")
}
