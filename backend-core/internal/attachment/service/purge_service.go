package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// PurgeJobName is the periodic job that removes expired and orphaned attachments (M5 R9).
	PurgeJobName = "attachments.purge"

	logPurgeKept = "chat attachment purge kept a row; ragx could not delete it"
)

// AttachmentPurgeService removes attachments that are due: marked by a deleted conversation or a user delete, past the
// retention, or never attached to a conversation within the grace. Ragx deletes the bytes and index points first; a row
// is dropped only after ragx answered, so an outage keeps it for the next run.
type AttachmentPurgeService interface {
	// Purge returns how many rows it removed.
	Purge(ctx context.Context) (int64, error)
}

// AttachmentDeleter is the part of ragx.Caller the purge uses; DeleteAttachment treats an unknown attachment as deleted.
type AttachmentDeleter interface {
	DeleteAttachment(ctx context.Context, conversationID, attachmentID uuid.UUID) error
}

type PurgeDeps struct {
	DB     postgres.TxStarter
	Repo   repository.AttachmentRepo
	Ragx   AttachmentDeleter
	Config config.AttachmentConfig
	Log    *slog.Logger
	Now    func() time.Time
}

type AttachmentPurgeServiceImpl struct{ deps PurgeDeps }

func NewAttachmentPurgeService(deps PurgeDeps) AttachmentPurgeService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &AttachmentPurgeServiceImpl{deps: deps}
}

func (s *AttachmentPurgeServiceImpl) Purge(ctx context.Context) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		claimed, deleted, err := s.batch(ctx)
		total += int64(deleted)
		// A short batch or a batch ragx refused part of ends the run: the kept rows are the next run's, and looping on
		// them while ragx is down would never end.
		if err != nil || claimed < s.deps.Config.PurgeBatch || deleted < claimed {
			return total, err
		}
	}
}

// batch claims up to PurgeBatch due rows under FOR UPDATE SKIP LOCKED (two workers never take the same row) and drops
// the ones ragx confirmed, in one transaction.
func (s *AttachmentPurgeServiceImpl) batch(ctx context.Context) (claimed, deleted int, err error) {
	now := s.deps.Now()
	cutoff := repository.Cutoffs{Expired: now.Add(-s.deps.Config.Retention), Orphaned: now.Add(-s.deps.Config.OrphanGrace)}
	err = postgres.WithTransaction(ctx, s.deps.DB, func(tx pgx.Tx) error {
		rows, err := s.deps.Repo.ClaimDue(ctx, tx, cutoff, s.deps.Config.PurgeBatch)
		if err != nil {
			return err
		}
		claimed = len(rows)
		for _, row := range rows {
			if s.removeFromRagx(ctx, row) != nil {
				continue
			}
			if err := s.deps.Repo.Delete(ctx, tx, row.ID); err != nil {
				return err
			}
			deleted++
		}
		return nil
	})
	return claimed, deleted, errors.Normalize(err)
}

// removeFromRagx deletes one attachment under its own org and conversation; the purge job has no request, so the
// tenant comes from the row.
func (s *AttachmentPurgeServiceImpl) removeFromRagx(ctx context.Context, row model.Attachment) error {
	err := s.deps.Ragx.DeleteAttachment(tenant.WithID(ctx, row.TenantID), row.ConversationID, row.ID)
	if err != nil {
		s.deps.Log.WarnContext(ctx, logPurgeKept, fieldAttachment, row.ID.String(), logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
	return err
}
