package integration

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
)

type auditRetentionDB struct {
	postgres.DBTX
	query   string
	args    []any
	batches []int64
}

func (db *auditRetentionDB) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	db.query, db.args = query, args
	tag, err := db.DBTX.Exec(ctx, query, args...)
	db.batches = append(db.batches, tag.RowsAffected())
	return tag, err
}

func TestAuditRetention_OnlyExpiredToolCallsAcrossTenants(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := t.Context() // Maintenance deliberately has no tenant context.
	now := time.Now().UTC().Truncate(time.Microsecond)
	cutoff := now.Add(-90 * 24 * time.Hour)
	for _, org := range []string{"audit-a", "audit-b"} {
		_, err := pool.Exec(ctx, `INSERT INTO audit_events (tenant_id,actor,action,target_type,created_at)
			SELECT $1,'synthetic','tool.call','tool',$2 FROM generate_series(1,3)`, org, cutoff.Add(-time.Hour))
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO audit_events (tenant_id,actor,action,target_type,created_at)
			VALUES ($1,'synthetic','tool.call','tool',$2),($1,'synthetic','tool.call','tool',$3),
			($1,'synthetic','approval.decided','approval',$4)`, org, cutoff, now, cutoff.Add(-time.Hour))
		require.NoError(t, err)
	}
	// Keep the selective partial index cheaper than scanning unrelated audit history.
	_, err := pool.Exec(ctx, `INSERT INTO audit_events (tenant_id,actor,action,target_type,created_at)
		SELECT 'audit-a','synthetic','settings.changed','settings',$1 FROM generate_series(1,10000)`, cutoff.Add(-time.Hour))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `ANALYZE audit_events`)
	require.NoError(t, err)
	db := &auditRetentionDB{DBTX: pool}
	var logs bytes.Buffer
	retention := audit.NewRetention(db, config.AuditRetentionConfig{ToolCallRetention: 90 * 24 * time.Hour, RetentionBatch: 2}, func() time.Time { return now }, slog.New(slog.NewJSONHandler(&logs, nil)))
	deleted, err := retention.PurgeToolCalls(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 6, deleted)
	require.Equal(t, []int64{2, 2, 2, 0}, db.batches)
	var remaining int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit_events`).Scan(&remaining))
	require.Equal(t, 10006, remaining)
	for _, org := range []string{"audit-a", "audit-b"} {
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE tenant_id=$1 AND action='tool.call' AND created_at >= $2`, org, cutoff).Scan(&remaining))
		require.Equal(t, 2, remaining)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE tenant_id=$1 AND action='approval.decided' AND created_at < $2`, org, cutoff).Scan(&remaining))
		require.Equal(t, 1, remaining)
	}
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='settings.changed'`).Scan(&remaining))
	require.Equal(t, 10000, remaining)
	require.Contains(t, logs.String(), `"msg":"tool call audit purged"`)
	require.Contains(t, logs.String(), `"deleted":6`)
	require.Contains(t, logs.String(), `"duration_ms":`)
	rows, err := pool.Query(ctx, "EXPLAIN "+db.query, db.args...)
	require.NoError(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		require.NoError(t, rows.Scan(&line))
		plan = append(plan, line)
	}
	require.NoError(t, rows.Err())
	require.Contains(t, strings.Join(plan, "\n"), "idx_audit_events_tool_calls")
	deleted, err = retention.PurgeToolCalls(ctx)
	require.NoError(t, err)
	require.Zero(t, deleted)
}
