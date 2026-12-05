package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const (
	widgetSessionPriorMigration = "20261206000001_members.sql"
	widgetSessionColumnQuery    = `SELECT count(*) FROM information_schema.columns WHERE table_name = 'conversations' AND column_name = 'widget_session_id'`
	widgetSessionIndexQuery     = `SELECT count(*) FROM pg_indexes WHERE tablename = 'conversations' AND indexname = 'idx_conversations_widget_session'`
)

func TestWidgetSessionMigration_UpAndDownKeepOldRows(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()
	require.Equal(t, 1, countRows(t, pool, widgetSessionColumnQuery))
	require.Equal(t, 1, countRows(t, pool, widgetSessionIndexQuery))

	// A widget conversation from before the change keeps NULL, so no page session matches it.
	seedReadyOrg(t, pool, "org-a")
	agent := seedAgent(t, pool, "org-a", "A").String()
	require.NoError(t, insertWidget(t, ctx, pool, widgetID, "org-a", agent, "wk_a"))
	require.NoError(t, insertVisitor(t, ctx, pool, visitorID, "org-a", widgetID))
	_, err := pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, channel, widget_id, visitor_id) VALUES ($1, 'org-a', $2, 'widget', $3, $4)`,
		widgetConvID, agent, widgetID, visitorID)
	require.NoError(t, err)
	require.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM conversations WHERE id = $1 AND widget_session_id IS NULL`, widgetConvID))

	require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, widgetSessionPriorMigration))
	require.Zero(t, countRows(t, pool, widgetSessionColumnQuery))
	require.Zero(t, countRows(t, pool, widgetSessionIndexQuery))
	require.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM conversations WHERE id = $1`, widgetConvID), "down keeps the rows")

	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	require.Equal(t, 1, countRows(t, pool, widgetSessionColumnQuery))
	require.Equal(t, 1, countRows(t, pool, widgetSessionIndexQuery))
}
