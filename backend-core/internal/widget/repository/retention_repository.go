package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type RetentionRepo interface {
	convrepository.WidgetRetentionRepo
	ListAcrossTenants(context.Context, postgres.DBTX) ([]model.Widget, error)
	PurgeVisitors(context.Context, postgres.DBTX, uuid.UUID, time.Time, int) (int64, error)
}
type retentionRepo struct {
	convrepository.WidgetRetentionRepo
}

func NewRetentionRepo() RetentionRepo { return retentionRepo{convrepository.NewWidgetRetentionRepo()} }

// The scheduled job discovers ownership here; all subsequent writes require its tenant context.
func (retentionRepo) ListAcrossTenants(ctx context.Context, db postgres.DBTX) ([]model.Widget, error) {
	rows, err := db.Query(ctx, `SELECT id,tenant_id,retention_days FROM widgets WHERE NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id=widgets.tenant_id AND o.deleted_at IS NOT NULL) ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var widgets []model.Widget
	for rows.Next() {
		var w model.Widget
		if err := rows.Scan(&w.ID, &w.TenantID, &w.RetentionDays); err != nil {
			return nil, err
		}
		widgets = append(widgets, w)
	}
	return widgets, rows.Err()
}

// The service transaction keeps row locks through ledger anonymization and deletion.
func (retentionRepo) PurgeVisitors(ctx context.Context, db postgres.DBTX, wid uuid.UUID, cutoff time.Time, batch int) (int64, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := db.Query(ctx, `SELECT v.id FROM widget_visitors v WHERE v.tenant_id=$1 AND v.widget_id=$2 AND v.last_seen_at<$3
 AND NOT EXISTS(SELECT 1 FROM organizations o WHERE o.id=v.tenant_id AND o.deleted_at IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM conversations c WHERE c.visitor_id=v.id)
 ORDER BY v.last_seen_at,v.id LIMIT $4 FOR UPDATE SKIP LOCKED`, org, wid, cutoff, batch)
	if err != nil {
		return 0, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if _, err := db.Exec(ctx, `UPDATE llm_usage SET visitor_id=NULL WHERE tenant_id=$1 AND visitor_id=ANY($2)`, org, ids); err != nil {
		return 0, err
	}
	tag, err := db.Exec(ctx, `DELETE FROM widget_visitors WHERE tenant_id=$1 AND widget_id=$2 AND id=ANY($3)`, org, wid, ids)
	return tag.RowsAffected(), err
}
