package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type DeletionRepo struct{}

const lifecycleLockPrefix = "organization-lifecycle:"

func NewDeletionRepo() DeletionRepo { return DeletionRepo{} }

func (DeletionRepo) LockProvision(ctx context.Context, db postgres.DBTX, id string) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_lock_shared(hashtextextended($1, 0))`, lifecycleLockPrefix+id)
	return err
}

func (DeletionRepo) UnlockProvision(ctx context.Context, db postgres.DBTX, id string) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_unlock_shared(hashtextextended($1, 0))`, lifecycleLockPrefix+id)
	return err
}

func (DeletionRepo) CleanupIdentifiers(ctx context.Context, db postgres.DBTX) (model.DeletionIdentifiers, error) {
	var result model.DeletionIdentifiers
	id, err := tenant.ID(ctx)
	if err != nil {
		return result, err
	}
	result.Keys, err = cleanupCacheKeys(ctx, db, id)
	if err != nil {
		return result, err
	}
	rows, err := db.Query(ctx, `SELECT id FROM widget_visitors WHERE tenant_id = $1
		UNION SELECT payload->>'visitorId' FROM outbox WHERE tenant_id = $1 AND topic = $2 AND payload->>'visitorId' IS NOT NULL`, id, convmodel.StreamChatRuns)
	if err != nil {
		return result, err
	}
	result.Visitors, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return result, err
	}
	rows, err = db.Query(ctx, `SELECT DISTINCT target_id FROM audit_events WHERE tenant_id = $1 AND action = 'tool.call'`, id)
	if err != nil {
		return result, err
	}
	result.ToolNames, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return result, err
	}
	rows, err = db.Query(ctx, `SELECT id, deadline_at FROM runs WHERE tenant_id = $1 AND lease_token IS NOT NULL`, id)
	if err != nil {
		return result, err
	}
	result.Runs, err = pgx.CollectRows(rows, pgx.RowToStructByPos[model.DeletionRun])
	return result, err
}

func (DeletionRepo) HasLiveExecutors(ctx context.Context, db postgres.DBTX, grace time.Duration) (bool, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	var active bool
	err = db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE tenant_id=$1 AND lease_until + make_interval(secs => $2::float8) > now())`, id, grace.Seconds()).Scan(&active)
	return active, err
}

func (DeletionRepo) LockLifecycle(ctx context.Context, db postgres.DBTX, id string) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, lifecycleLockPrefix+id)
	return err
}

func (DeletionRepo) UnlockLifecycle(ctx context.Context, db postgres.DBTX, id string) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, lifecycleLockPrefix+id)
	return err
}

func (DeletionRepo) LockDeletion(ctx context.Context, db postgres.DBTX, id string) error {
	_, err := db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lifecycleLockPrefix+id)
	return err
}

func (DeletionRepo) MarkDeleting(ctx context.Context, db postgres.DBTX, id string) (model.Organization, error) {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return model.Organization{}, err
	}
	return scanOrganization(db.QueryRow(ctx, `UPDATE organizations SET ragx_status = $3, ragx_error_code = '', updated_at = now()
 WHERE id = $1 AND tenant_id = $2 RETURNING `+organizationColumns, id, platformID, model.RagxStatusDeleting))
}

func (DeletionRepo) CancelWork(ctx context.Context, db postgres.DBTX) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if _, err = db.Exec(ctx, `UPDATE approvals SET status = 'cancelled' WHERE tenant_id = $1 AND status = 'pending'`, id); err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE runs SET status = 'cancelled', pending_approval = NULL, finished_at = now()
 WHERE tenant_id = $1 AND status IN ('running', 'awaiting_approval', 'resumed')`, id)
	return err
}

func (DeletionRepo) SaveBillingTotals(ctx context.Context, db postgres.DBTX) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO deleted_organization_usage (tenant_id, org_id, cost_usd, input_tokens, output_tokens)
 SELECT $2, $1, COALESCE(sum(cost_usd), 0), COALESCE(sum(input_tokens), 0), COALESCE(sum(output_tokens), 0)
 FROM llm_usage WHERE tenant_id = $1 ON CONFLICT (org_id) DO NOTHING`, id, tenant.PlatformID)
	return err
}

// TenantTables includes future tenant tables automatically. Children precede parents so a batch never
// cascades through an entire organization. Self references use their existing SET NULL/CASCADE policy.
func (DeletionRepo) TenantTables(ctx context.Context, db postgres.DBTX) ([]string, error) {
	rows, err := db.Query(ctx, `WITH RECURSIVE tables AS (
 SELECT c.oid, c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
 JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'tenant_id' AND NOT a.attisdropped
 WHERE n.nspname = 'public' AND c.relkind = 'r'
 ), paths AS (
 SELECT oid AS root, oid AS node, ARRAY[oid] AS visited, 0 AS depth FROM tables
 UNION ALL SELECT p.root, f.confrelid, p.visited || f.confrelid, p.depth + 1
 FROM paths p JOIN pg_constraint f ON f.conrelid = p.node AND f.contype = 'f'
 JOIN tables t ON t.oid = f.confrelid WHERE NOT f.confrelid = ANY(p.visited)
 ) SELECT t.relname FROM tables t LEFT JOIN paths p ON p.node = t.oid
 GROUP BY t.oid, t.relname ORDER BY max(p.depth), t.relname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (DeletionRepo) DeleteBatch(ctx context.Context, db postgres.DBTX, table string, limit int) (int64, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	name := pgx.Identifier{"public", table}.Sanitize()
	if table == "llm_usage" {
		tag, err := db.Exec(ctx, `UPDATE llm_usage SET tenant_id = $3, call_key = 'deleted-usage:' || id::text,
			run_id = NULL, conversation_id = NULL, provider_id = NULL, request_id = '', widget_id = NULL, visitor_id = NULL, mcp_key_id = NULL
			WHERE ctid IN (SELECT ctid FROM llm_usage WHERE tenant_id = $1 LIMIT $2)`, id, limit, tenant.PlatformID)
		return tag.RowsAffected(), err
	}
	tag, err := db.Exec(ctx, fmt.Sprintf(`DELETE FROM %s WHERE ctid IN (SELECT ctid FROM %s WHERE tenant_id = $1 LIMIT $2)`, name, name), id, limit)
	return tag.RowsAffected(), err
}

func (DeletionRepo) SetError(ctx context.Context, db postgres.DBTX, id, code string) error {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `UPDATE organizations SET ragx_error_code = $3, updated_at = now()
 WHERE id = $1 AND tenant_id = $2 AND ragx_status = $4`, id, platformID, code, model.RagxStatusDeleting)
	return err
}

func (DeletionRepo) DeleteOrganization(ctx context.Context, db postgres.DBTX, id string) error {
	platformID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `DELETE FROM organizations WHERE id = $1 AND tenant_id = $2 AND ragx_status = $3`, id, platformID, model.RagxStatusDeleting)
	return err
}

func cleanupCacheKeys(ctx context.Context, db postgres.DBTX, id string) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT id::text FROM runs WHERE tenant_id = $1
		UNION SELECT id::text FROM widgets WHERE tenant_id = $1
 UNION SELECT id::text FROM providers WHERE tenant_id = $1
 UNION SELECT id::text FROM mcp_servers WHERE tenant_id = $1
		UNION SELECT payload->>'runId' FROM outbox WHERE tenant_id = $1 AND topic = $2 AND payload->>'runId' IS NOT NULL
		UNION SELECT payload->>'widgetId' FROM outbox WHERE tenant_id = $1 AND topic = $2 AND payload->>'widgetId' IS NOT NULL`, id, convmodel.StreamChatRuns)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
