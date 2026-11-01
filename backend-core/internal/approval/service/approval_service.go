// Package service holds the approval domain's use cases. Every write to a parked run, its approvals or its message is
// one conversation ChatStore transaction (rule 13): this package keeps only the cross-tenant expiry sweep, which opens
// no transaction itself.
package service

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// expireBatchSize is how many candidate runs one read of the sweep takes; a full batch means there may be more.
	expireBatchSize = 100

	logExpiryFailed = "tool approval expiry failed"
	logExpired      = "tool approvals expired"
)

// ParkedRunExpirer closes one parked run whose approvals are due (R4). The consumer declares it (rule 2);
// conversation ChatStore implements it. ctx carries the run's tenant and its conversation owner.
type ParkedRunExpirer interface {
	ExpireParkedRun(ctx context.Context, conversationID, runID uuid.UUID) (int, error)
}

// ExpiryReader is the sweep's cross-tenant, lock-free read of the runs that have a due approval (the consumer declares
// it, rule 2); approvalrepository.ApprovalRepo satisfies it.
type ExpiryReader interface {
	ExpiryCandidates(ctx context.Context, db postgres.DBTX, limit int) ([]approvalmodel.ExpiryCandidate, error)
}

// ApprovalService is the periodic sweep that expires approvals nobody decided (R4).
type ApprovalService interface {
	// ExpireDue reads the runs with a due approval and asks the expirer to close each in its own transaction, with a ctx
	// that carries that run's tenant and conversation owner. It opens no transaction itself and returns how many
	// approvals were expired.
	ExpireDue(ctx context.Context) (int64, error)
}

type approvalServiceImpl struct {
	reader  ExpiryReader
	db      postgres.DBTX
	expirer ParkedRunExpirer
	log     *slog.Logger
}

// NewApprovalService wires the sweep. db is only handed to the read (the pool); the closes run in the expirer's own
// transactions.
func NewApprovalService(reader ExpiryReader, db postgres.DBTX, expirer ParkedRunExpirer, log *slog.Logger) ApprovalService {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &approvalServiceImpl{reader: reader, db: db, expirer: expirer, log: log}
}

// ExpiryContext is the sweep's per-run ctx: the candidate's tenant and its conversation owner, the same injection the
// chat worker makes for a job's user. Without the owner the conversation lock (user-scoped) answers
// CONVERSATION_NOT_FOUND and the sweep would expire nothing (R4).
func ExpiryContext(ctx context.Context, c approvalmodel.ExpiryCandidate) context.Context {
	return authmiddleware.WithUser(tenant.WithID(ctx, c.TenantID), authmodel.User{ID: c.UserID})
}

func (s *approvalServiceImpl) ExpireDue(ctx context.Context) (int64, error) {
	var total int64
	for {
		candidates, err := s.reader.ExpiryCandidates(ctx, s.db, expireBatchSize)
		if err != nil {
			return total, errors.Normalize(err)
		}
		expired := s.expireBatch(ctx, candidates)
		total += expired
		// A short batch is the last one. A full batch that expired nothing (every run raced by a consume, or failed) would
		// come back unchanged, so it ends the tick too; the next tick tries again.
		if len(candidates) < expireBatchSize || expired == 0 || ctx.Err() != nil {
			break
		}
	}
	if total > 0 {
		s.log.InfoContext(ctx, logExpired, logging.FieldCount, total)
	}
	return total, nil
}

// expireBatch closes each candidate on its own: a run that fails is logged once and the others still expire.
func (s *approvalServiceImpl) expireBatch(ctx context.Context, candidates []approvalmodel.ExpiryCandidate) int64 {
	var expired int64
	for _, c := range candidates {
		count, err := s.expirer.ExpireParkedRun(ExpiryContext(ctx, c), c.ConversationID, c.RunID)
		if err != nil {
			s.log.ErrorContext(ctx, logExpiryFailed, logging.FieldRunID, c.RunID, logging.FieldErrorCode, string(errors.CodeOf(errors.Normalize(err))))
			continue
		}
		expired += int64(count)
	}
	return expired
}
