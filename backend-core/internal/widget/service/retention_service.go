package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const retentionVisitorsField = "visitors"

type RetentionRepo interface {
	ListAcrossTenants(context.Context, postgres.DBTX) ([]model.Widget, error)
	PurgeConversations(context.Context, postgres.DBTX, uuid.UUID, time.Time, int) (int64, error)
	PurgeVisitors(context.Context, postgres.DBTX, uuid.UUID, time.Time, int) (int64, error)
}
type RetentionService interface {
	PurgeInactiveConversations(context.Context) (int64, error)
}
type RetentionServiceImpl struct {
	db   postgres.DBTX
	tx   TxRunner
	repo RetentionRepo
	cfg  config.WidgetConfig
	now  func() time.Time
	log  *slog.Logger
}

func NewRetentionService(db postgres.DBTX, tx TxRunner, repo RetentionRepo, cfg config.WidgetConfig, now func() time.Time, log *slog.Logger) RetentionService {
	return &RetentionServiceImpl{db: db, tx: tx, repo: repo, cfg: cfg, now: now, log: log}
}
func (s *RetentionServiceImpl) PurgeInactiveConversations(ctx context.Context) (int64, error) {
	start := s.now()
	widgets, err := s.repo.ListAcrossTenants(ctx, s.db)
	if err != nil {
		return 0, errors.Normalize(err)
	}
	var total, visitors int64
	var firstErr error
	// One failing widget must not starve the widgets after it; the first error is returned for the boundary to log once.
	for _, w := range widgets {
		scoped := tenant.WithID(ctx, w.TenantID)
		cutoff := start.Add(-time.Duration(w.RetentionDays) * retentionDay)
		count, err := s.purgeBatches(scoped, w.ID, cutoff, s.repo.PurgeConversations)
		total += count
		if err == nil {
			count, err = s.purgeBatches(scoped, w.ID, cutoff, s.repo.PurgeVisitors)
			visitors += count
		}
		if err != nil {
			if ctx.Err() != nil {
				return total, errors.Normalize(err)
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if firstErr != nil {
		return total, errors.Normalize(firstErr)
	}
	s.log.InfoContext(ctx, "widget conversations purged", logging.FieldCount, total, retentionVisitorsField, visitors, logging.FieldDurationMS, s.now().Sub(start).Milliseconds())
	return total, nil
}
func (s *RetentionServiceImpl) purgeBatches(ctx context.Context, wid uuid.UUID, cutoff time.Time, purge func(context.Context, postgres.DBTX, uuid.UUID, time.Time, int) (int64, error)) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		var count int64
		err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
			var err error
			count, err = purge(ctx, tx, wid, cutoff, s.cfg.PurgeBatch)
			return err
		})
		if err != nil {
			return total, err
		}
		total += count
		if count < int64(s.cfg.PurgeBatch) {
			return total, nil
		}
	}
}
