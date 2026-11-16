package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const OrganizationPurgeJob = "organization.retention.purge"

type RetentionService interface {
	EnqueueDue(context.Context) (int64, error)
}
type RetentionServiceImpl struct {
	pool      *pgxpool.Pool
	now       func() time.Time
	batchSize int
}

func NewRetentionService(pool *pgxpool.Pool, now func() time.Time, batchSize int) RetentionService {
	return &RetentionServiceImpl{pool: pool, now: now, batchSize: batchSize}
}

func (s *RetentionServiceImpl) EnqueueDue(ctx context.Context) (int64, error) {
	ctx = tenant.WithID(ctx, tenant.PlatformID)
	var count int64
	for range s.batchSize {
		found := false
		err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
			repo := repository.NewDeletionRepo()
			org, err := repo.NextDue(ctx, tx, s.now())
			if stderrors.Is(err, errors.ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			// The row lock serializes restore with the durable point of no return.
			if err := repo.SaveBillingTotals(tenant.WithID(ctx, org.ID), tx); err != nil {
				return err
			}
			if err := repo.StartPurge(ctx, tx, org.ID, s.now()); err != nil {
				return err
			}
			if _, err := jobs.EnqueueOutbox(ctx, tx, StreamOrganizationDeletes, deletionPayload{OrgID: org.ID}); err != nil {
				return err
			}
			found = true
			return nil
		})
		if err != nil {
			return count, errors.Normalize(err)
		}
		if !found {
			break
		}
		count++
	}
	return count, nil
}
