package repository

import (
	"context"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

func (DeletionRepo) SoftDelete(ctx context.Context, db postgres.DBTX, id string, now time.Time, retention time.Duration) (model.Organization, error) {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return model.Organization{}, err
	}
	return scanOrganization(db.QueryRow(ctx, `UPDATE organizations SET deleted_at=$3, purge_after=$4, updated_at=$3
 WHERE id=$1 AND tenant_id=$2 RETURNING `+organizationColumns, id, platformID, now, now.Add(retention)))
}

func (DeletionRepo) Restore(ctx context.Context, db postgres.DBTX, id string) (model.Organization, error) {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return model.Organization{}, err
	}
	org, err := scanOrganization(db.QueryRow(ctx, `UPDATE organizations SET deleted_at=NULL, purge_after=NULL, updated_at=now()
 WHERE id=$1 AND tenant_id=$2 AND purge_started_at IS NULL RETURNING `+organizationColumns, id, platformID))
	if err != nil && errors.CodeOf(err) == errors.CodeConflict {
		return model.Organization{}, errors.ErrOrgNameTaken
	}
	return org, err
}

func (DeletionRepo) NextDue(ctx context.Context, db postgres.DBTX, now time.Time) (model.Organization, error) {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return model.Organization{}, err
	}
	return scanOrganization(db.QueryRow(ctx, `SELECT `+organizationColumns+` FROM organizations
 WHERE tenant_id=$1 AND deleted_at IS NOT NULL AND purge_after <= $2 AND purge_started_at IS NULL
 ORDER BY purge_after, id FOR UPDATE SKIP LOCKED LIMIT 1`, platformID, now))
}

func (DeletionRepo) StartPurge(ctx context.Context, db postgres.DBTX, id string, now time.Time) error {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE organizations SET purge_started_at=$3, ragx_status=$4, ragx_error_code='', updated_at=$3
 WHERE id=$1 AND tenant_id=$2`, id, platformID, now, model.RagxStatusDeleting)
	return err
}
