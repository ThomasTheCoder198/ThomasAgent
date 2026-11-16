package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type WidgetRetentionRepo interface {
	PurgeConversations(context.Context, postgres.DBTX, uuid.UUID, time.Time, int) (int64, error)
}
type widgetRetentionRepo struct{}

func NewWidgetRetentionRepo() WidgetRetentionRepo { return widgetRetentionRepo{} }
func (widgetRetentionRepo) PurgeConversations(ctx context.Context, db postgres.DBTX, widgetID uuid.UUID, cutoff time.Time, batch int) (int64, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := db.Exec(ctx, `DELETE FROM conversations WHERE tenant_id=$1 AND widget_id=$2 AND channel='widget' AND id IN (
 SELECT c.id FROM conversations c WHERE c.tenant_id=$1 AND c.widget_id=$2 AND c.channel='widget' AND c.updated_at<$3
 AND NOT EXISTS(SELECT 1 FROM organizations o WHERE o.id=c.tenant_id AND o.deleted_at IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM runs r WHERE r.conversation_id=c.id AND r.status='running')
 ORDER BY c.updated_at,c.id LIMIT $4 FOR UPDATE SKIP LOCKED)`, org, widgetID, cutoff, batch)
	return tag.RowsAffected(), err
}
