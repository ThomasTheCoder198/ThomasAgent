package jobs

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const outboxTraceparentMigration = "20261018000002_outbox_traceparent.sql"

func TestOutboxTraceparentMigration_UpDownUp(t *testing.T) {
	container, err := tcpostgres.Run(t.Context(), "postgres:18.6-alpine", tcpostgres.WithDatabase("thomas"), tcpostgres.WithUsername("thomas"), tcpostgres.WithPassword("thomas"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	url, err := container.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, postgres.Migrate(t.Context(), url, migrations.FS, postgres.Up))
	pool, err := postgres.Open(t.Context(), url)
	require.NoError(t, err)
	defer pool.Close()
	var count int
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_name='outbox' AND column_name='traceparent'`).Scan(&count))
	require.Equal(t, 1, count)
	// Roll back every newer migration by target, regardless of how many are added later.
	require.NoError(t, postgres.MigrateDownTo(t.Context(), url, migrations.FS, outboxTraceparentMigration))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_name='outbox' AND column_name='traceparent'`).Scan(&count))
	require.Equal(t, 1, count, "newer migrations leave the outbox column alone")
	require.NoError(t, postgres.Migrate(t.Context(), url, migrations.FS, postgres.Down))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_name='outbox' AND column_name='traceparent'`).Scan(&count))
	require.Zero(t, count)
	require.NoError(t, postgres.Migrate(t.Context(), url, migrations.FS, postgres.Up))
	require.NoError(t, pool.QueryRow(t.Context(), `SELECT count(*) FROM information_schema.columns WHERE table_name='outbox' AND column_name='traceparent'`).Scan(&count))
	require.Equal(t, 1, count)
}
