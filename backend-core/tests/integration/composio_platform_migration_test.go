package integration

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const composioPlatformMigration = "20261105000001_composio_platform_key.sql"

func TestComposioPlatformMigration_DiscardsOnlyComposioSecretsAndRestoresSchema(t *testing.T) {
	ctx := t.Context()
	db := pgtest.Start(t)
	url := db.Config().ConnString()
	downThroughMigration(t, ctx, url, composioPlatformMigration)
	seedMCPOrg(t, db, "org-a")
	secret := seedMCPSecret(t, db, "org-a")
	retained := seedMCPSecret(t, db, "org-a")
	source := seedMCPSource(t, db, "org-a", "composio")
	_, err := db.Exec(ctx, `INSERT INTO composio_connections (tenant_id,source_id,secret_id,status) VALUES ('org-a',$1,$2,'unknown')`, source, secret)
	require.NoError(t, err)
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	var count int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM secrets WHERE id=$1`, secret).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM secrets WHERE id=$1`, retained).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM tool_sources WHERE id=$1`, source).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='composio_connections' AND column_name='secret_id'`).Scan(&count))
	require.Zero(t, count)
	downThroughMigration(t, ctx, url, composioPlatformMigration)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='composio_connections' AND column_name='secret_id' AND is_nullable='NO'`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM composio_connections`).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
}
