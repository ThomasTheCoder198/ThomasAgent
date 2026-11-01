package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const toolApprovalsMigration = "20261031000004_tool_approvals.sql"

func TestApprovalMigration_StatusAndApprovals(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	runID, convID := seedRun(t, db, "org-a", "running")
	_, err := db.Exec(ctx, `UPDATE runs SET status = 'awaiting_approval', pending_approval = '{"version":1}' WHERE id = $1`, runID)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO approvals (id, tenant_id, run_id, conversation_id, tool_call_id, tool_name, input_sha256, status, expires_at)
		VALUES ('appr_1', 'org-a', $1, $2, 'call_1', 'app_sample_create_note', 'h', 'pending', now() + interval '30 minutes')`, runID, convID)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO approvals (id, tenant_id, run_id, conversation_id, tool_call_id, tool_name, input_sha256, status, expires_at)
		VALUES ('appr_2', 'org-a', $1, $2, 'call_1', 'x', 'h', 'pending', now())`, runID, convID)
	require.Error(t, err, "one approval per (run, tool call)")
	_, err = db.Exec(ctx, `UPDATE approvals SET status = 'maybe' WHERE id = 'appr_1'`)
	require.Error(t, err)

	// A second conversation run may begin while one is parked: uq_runs_one_active covers only 'running'.
	_, err = db.Exec(ctx, `INSERT INTO runs (id, tenant_id, conversation_id, assistant_message_id, status, deadline_at, request_id)
		VALUES (gen_random_uuid(), 'org-a', $1, 'm2', 'running', now() + interval '5 minutes', 'req_abcdefgh')`, convID)
	require.NoError(t, err)
}

// Composite (id, tenant_id) keys (index Review Focus 7): an approval or a continuation link can never cross tenants.
func TestApprovalMigration_CrossTenantRowsAreRejected(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	runA, convA := seedRun(t, db, "org-a", "awaiting_approval")
	runB, convB := seedRun(t, db, "org-b", "running")
	for name, stmt := range map[string]struct {
		sql  string
		args []any
	}{
		"approval of another org's run": {`INSERT INTO approvals (id, tenant_id, run_id, conversation_id, tool_call_id, tool_name, input_sha256, status, expires_at)
			VALUES ('appr_x1', 'org-b', $1, $2, 'c', 't', 'h', 'pending', now())`, []any{runA, convB}},
		"approval naming another org's conversation": {`INSERT INTO approvals (id, tenant_id, run_id, conversation_id, tool_call_id, tool_name, input_sha256, status, expires_at)
			VALUES ('appr_x2', 'org-a', $1, $2, 'c', 't', 'h', 'pending', now())`, []any{runA, convB}},
		"continuation of another org's run": {`UPDATE runs SET resumed_from_run_id = $1 WHERE id = $2`, []any{runA, runB}},
	} {
		_, err := db.Exec(ctx, stmt.sql, stmt.args...)
		require.True(t, postgres.IsForeignKeyViolation(err), "%s: %v", name, err)
	}
	_, err := db.Exec(ctx, `INSERT INTO approvals (id, tenant_id, run_id, conversation_id, tool_call_id, tool_name, input_sha256, status, expires_at)
		VALUES ('appr_ok', 'org-a', $1, $2, 'c', 't', 'h', 'pending', now())`, runA, convA)
	require.NoError(t, err)
}

func TestApprovalMigration_DownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	runID, _ := seedRun(t, pool, "org-a", "running")
	_, err := pool.Exec(ctx, `UPDATE runs SET status = 'awaiting_approval' WHERE id = $1`, runID)
	require.NoError(t, err)
	resumedID, _ := seedRun(t, pool, "org-a", "running")
	_, err = pool.Exec(ctx, `UPDATE runs SET status = 'resumed' WHERE id = $1`, resumedID)
	require.NoError(t, err)
	url := pool.Config().ConnString()
	downThroughMigration(t, ctx, url, toolApprovalsMigration) // existing helper in chat_migration_test.go
	var status string
	require.NoError(t, pool.QueryRow(ctx, `SELECT status FROM runs WHERE id = $1`, runID).Scan(&status))
	require.Equal(t, "cancelled", status, "down turns parked runs into cancelled before restoring the constraint")
	require.NoError(t, pool.QueryRow(ctx, `SELECT status FROM runs WHERE id = $1`, resumedID).Scan(&status))
	require.Equal(t, "completed", status, "down turns resumed runs into completed")
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
}
