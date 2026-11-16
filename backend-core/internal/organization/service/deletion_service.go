package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const StreamOrganizationDeletes = "thomas.organization.delete.requested"
const FieldConfirmName = "confirmName"
const auditActionDelete = "organization.delete"

type deletionPayload struct {
	OrgID string `json:"orgId"`
}

func validateDeletion(ctx context.Context, id string) error {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if platformID != tenant.PlatformID {
		return errors.ErrForbidden
	}
	if id == tenant.PlatformID {
		return errors.ErrOrgNotDeletable
	}
	if !isOrgID(id) {
		return errors.ErrNotFound
	}
	return nil
}

func (s *OrganizationServiceImpl) DeleteOrganization(ctx context.Context, id, confirmName string) (model.Organization, error) {
	if err := validateDeletion(ctx, id); err != nil {
		return model.Organization{}, err
	}
	if s.retention <= 0 {
		return model.Organization{}, errors.ErrInternalError
	}
	var saved model.Organization
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		saved, err = s.enqueueDeletion(ctx, tx, id, confirmName)
		return err
	})
	if err == nil && s.stopper != nil {
		if stopErr := s.stopper.StopOrganization(ctx, id); stopErr != nil {
			_ = repository.NewDeletionRepo().SetError(ctx, s.pool, id, string(errors.CodeOf(stopErr)))
		}
	}
	return saved, err
}

func (s *OrganizationServiceImpl) enqueueDeletion(ctx context.Context, tx pgx.Tx, id, confirmName string) (model.Organization, error) {
	repo := repository.NewDeletionRepo()
	if err := repo.LockDeletion(ctx, tx, id); err != nil {
		return model.Organization{}, err
	}
	org, err := s.repo.GetOrganizationForUpdate(ctx, tx, id)
	if err != nil {
		return model.Organization{}, err
	}
	if confirmName != org.Name {
		return model.Organization{}, errors.FieldError(FieldConfirmName, errors.FieldCodeInvalid)
	}
	if org.PurgeStartedAt != nil {
		_, err := jobs.EnqueueOutbox(ctx, tx, StreamOrganizationDeletes, deletionPayload{OrgID: id})
		return org, err
	}
	if org.DeletedAt != nil || org.RagxStatus == model.RagxStatusDeleting {
		return org, nil
	}
	if err := prepareDeletion(ctx, tx, org); err != nil {
		return model.Organization{}, err
	}
	return repo.SoftDelete(ctx, tx, id, s.now(), s.retention)
}

func prepareDeletion(ctx context.Context, tx pgx.Tx, org model.Organization) error {
	repo := repository.NewDeletionRepo()
	scoped := tenant.WithID(ctx, org.ID)
	if err := repo.CancelWork(scoped, tx); err != nil {
		return err
	}
	return audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: auditActionDelete, TargetType: auditTargetOrganization, TargetID: org.ID, Metadata: map[string]any{"name": org.Name}})
}

type RagxDeleter interface{ DeleteOrg(context.Context) error }
type TenantCache interface {
	PurgeOrganization(context.Context, string) error
	StopOrganization(context.Context, string) error
}

type OrganizationReader interface {
	GetOrganization(context.Context, string) (model.Organization, error)
}
type DeletionService interface {
	Handle(context.Context, jobs.Message) error
}

type DeletionServiceImpl struct {
	pool          *pgxpool.Pool
	organizations OrganizationReader
	ragx          RagxDeleter
	cache         TenantCache
	batchSize     int
	finishGrace   time.Duration
}

func NewDeletionService(pool *pgxpool.Pool, organizations OrganizationReader, ragx RagxDeleter, cache TenantCache, batchSize int, finishGrace time.Duration) DeletionService {
	return &DeletionServiceImpl{pool: pool, organizations: organizations, ragx: ragx, cache: cache, batchSize: batchSize, finishGrace: finishGrace}
}

// Handle is resumable: successful batches are committed independently, and ragx deletion is idempotent.
func (s *DeletionServiceImpl) Handle(ctx context.Context, msg jobs.Message) (failure error) {
	var payload deletionPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return errors.ErrValidationFailed.WithCause(err)
	}
	if !isOrgID(payload.OrgID) {
		return errors.ErrOrgNotDeletable
	}
	ctx = tenant.WithID(ctx, tenant.PlatformID)
	repo := repository.NewDeletionRepo()
	connection, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer connection.Release()
	if err := repo.LockLifecycle(ctx, connection, payload.OrgID); err != nil {
		return err
	}
	defer func() { _ = repo.UnlockLifecycle(context.WithoutCancel(ctx), connection, payload.OrgID) }()
	defer func() {
		if failure != nil {
			_ = repo.SetError(ctx, s.pool, payload.OrgID, string(errors.CodeOf(failure)))
		}
	}()
	return s.deleteOrganization(ctx, payload.OrgID)
}

func (s *DeletionServiceImpl) deleteOrganization(ctx context.Context, id string) error {
	repo := repository.NewDeletionRepo()
	org, err := s.organizations.GetOrganization(ctx, id)
	if stderrors.Is(err, errors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if org.RagxStatus != model.RagxStatusDeleting || org.PurgeStartedAt == nil {
		return nil // Ignore stale delivery after a restore; only the scheduler may start a purge.
	}
	scoped := tenant.WithID(ctx, org.ID)
	if err := s.cache.StopOrganization(ctx, org.ID); err != nil {
		return err
	}
	live, err := repo.HasLiveExecutors(scoped, s.pool, s.finishGrace)
	if err != nil {
		return err
	}
	if live {
		return errors.ErrProviderUnavailable
	}
	if err := s.ragx.DeleteOrg(scoped); err != nil {
		return err
	}
	if err := s.cache.PurgeOrganization(ctx, org.ID); err != nil {
		return err
	}
	return s.purgeTenant(ctx, org.ID)
}

func (s *DeletionServiceImpl) purgeTenant(ctx context.Context, id string) error {
	repo := repository.NewDeletionRepo()
	scoped := tenant.WithID(ctx, id)
	tables, err := repo.TenantTables(ctx, s.pool)
	if err != nil {
		return err
	}
	for _, table := range tables {
		for {
			count, err := repo.DeleteBatch(scoped, s.pool, table, s.batchSize)
			if err != nil {
				return err
			}
			if count == 0 {
				break
			}
		}
	}
	return repo.DeleteOrganization(ctx, s.pool, id)
}
