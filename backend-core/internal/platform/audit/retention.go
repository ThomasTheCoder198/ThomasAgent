package audit

import (
	"context"
	"log/slog"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/periodic"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	ToolCallPurgeJob = "audit.tool-calls.purge"
	logKeyDeleted    = "deleted"
	// The literal action lets Postgres match the partial index even with a generic plan.
	purgeToolCallsSQL = `DELETE FROM audit_events WHERE id IN (
		SELECT id FROM audit_events WHERE action = 'tool.call' AND created_at < $1
 AND NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id=audit_events.tenant_id AND o.deleted_at IS NOT NULL)
		ORDER BY created_at LIMIT $2
	)`
)

type Retention struct {
	db  postgres.DBTX
	cfg config.AuditRetentionConfig
	now func() time.Time
	log *slog.Logger
}

func NewRetention(db postgres.DBTX, cfg config.AuditRetentionConfig, now func() time.Time, log *slog.Logger) *Retention {
	return &Retention{db: db, cfg: cfg, now: now, log: log}
}

func (r *Retention) PurgeToolCalls(ctx context.Context) (int64, error) {
	started := time.Now()
	cutoff := r.now().Add(-r.cfg.ToolCallRetention)
	deleted, err := periodic.PurgeInBatches(ctx, r.cfg.RetentionBatch, func(ctx context.Context) (int64, error) {
		batch, err := r.db.Exec(ctx, purgeToolCallsSQL, cutoff, r.cfg.RetentionBatch)
		if err != nil {
			return 0, errors.ErrInternalError.WithCause(err)
		}
		return batch.RowsAffected(), nil
	})
	if err != nil {
		return deleted, err
	}
	r.log.InfoContext(ctx, "tool call audit purged", logKeyDeleted, deleted, logging.FieldDurationMS, time.Since(started).Milliseconds())
	return deleted, nil
}
