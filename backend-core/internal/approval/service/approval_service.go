// Package service holds the approval domain's use cases. Every write to a parked run, its approvals or its message is
// one conversation ChatStore transaction (rule 13): this package keeps only the cross-tenant expiry sweep, which opens
// no transaction itself.
package service

import (
	"context"

	"github.com/google/uuid"
)

// ParkedRunExpirer closes one parked run whose approvals are due (R4). The consumer declares it (rule 2);
// conversation ChatStore implements it. ctx carries the run's tenant and its conversation owner.
type ParkedRunExpirer interface {
	ExpireParkedRun(ctx context.Context, conversationID, runID uuid.UUID) (int, error)
}

// ApprovalService is the periodic sweep that expires approvals nobody decided. Its implementation arrives with the
// sweep job (3a.3-5); the repository methods it reads (ExpiryCandidates, ExpireForRun) are implemented and tested now.
type ApprovalService interface {
	ExpireDue(ctx context.Context) (int64, error)
}
