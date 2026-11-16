package service

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const auditActionRestore = "organization.restore"

func (s *OrganizationServiceImpl) RestoreOrganization(ctx context.Context, id string) (model.Organization, error) {
	if err := validateDeletion(ctx, id); err != nil {
		return model.Organization{}, err
	}
	var saved model.Organization
	err := postgres.WithTransaction(ctx, s.pool, func(tx pgx.Tx) error {
		org, err := s.repo.GetOrganizationForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if org.PurgeStartedAt != nil || org.RagxStatus == model.RagxStatusDeleting {
			return errors.ErrOrgRestoreConflict
		}
		if org.DeletedAt == nil {
			saved = org
			return nil
		}
		saved, err = repository.NewDeletionRepo().Restore(ctx, tx, id)
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: auditActionRestore, TargetType: auditTargetOrganization, TargetID: id})
	})
	return saved, err
}
