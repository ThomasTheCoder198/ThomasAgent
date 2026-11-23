package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const googleMigration = "20261122000003_google.sql"

func insertKBSource(ctx context.Context, db postgres.DBTX, org string, kb uuid.UUID, drive string) error {
	_, err := db.Exec(ctx, `INSERT INTO kb_sources (id, tenant_id, kb_id, kind, drive_file_id, name) VALUES (gen_random_uuid(), $1, $2, 'google_doc', $3, 'Doc')`, org, kb, drive)
	return err
}

// Both directions run on the throwaway container of pgtest, never on a dev database (owner rule).
func TestGoogleMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	user := seedUser(t, pool, "owner@test.local")
	secretA := seedMCPSecret(t, pool, "org-a")

	t.Run("one connection per org, never the platform tenant", func(t *testing.T) {
		insert := func(org string) error {
			_, err := pool.Exec(ctx, `INSERT INTO google_connections (tenant_id, id, email, access_secret_id, expires_at) VALUES ($1, gen_random_uuid(), 'a@x.test', $2, now())`, org, secretA)
			return err
		}
		require.Error(t, insert("default"))
		require.NoError(t, insert("org-a"))
		require.Error(t, insert("org-a"), "tenant_id is unique")
		_, err := pool.Exec(ctx, `UPDATE google_connections SET status = 'weird' WHERE tenant_id = 'org-a'`)
		require.ErrorContains(t, err, "ck_google_connections_status")
	})

	t.Run("a state is unique and bound to org and user", func(t *testing.T) {
		insert := func(state, org string) error {
			_, err := pool.Exec(ctx, `INSERT INTO google_oauth_states (state, tenant_id, user_id, code_verifier_secret_id, expires_at) VALUES ($1, $2, $3, $4, now())`, state, org, user, secretA)
			return err
		}
		require.NoError(t, insert("s1", "org-a"))
		require.Error(t, insert("s1", "org-a"))
		require.True(t, postgres.IsForeignKeyViolation(insert("s2", "no-such-org")))
	})

	t.Run("a Drive file links once per KB", func(t *testing.T) {
		kb := uuid.New()
		require.NoError(t, insertKBSource(ctx, pool, "org-a", kb, "drive-1"))
		require.Error(t, insertKBSource(ctx, pool, "org-a", kb, "drive-1"), "same file twice in one KB")
		require.NoError(t, insertKBSource(ctx, pool, "org-a", uuid.New(), "drive-1"), "another KB may link it")
		require.NoError(t, insertKBSource(ctx, pool, "org-b", kb, "drive-1"), "another org may link it")
		require.Error(t, insertKBSource(ctx, pool, "default", kb, "drive-2"))
		_, err := pool.Exec(ctx, `UPDATE kb_sources SET status = 'weird' WHERE tenant_id = 'org-a'`)
		require.ErrorContains(t, err, "ck_kb_sources_status")
	})

	t.Run("down drops the tables, up restores them", func(t *testing.T) {
		require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, googleMigration))
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Down))
		for _, table := range []string{"google_connections", "google_oauth_states", "kb_sources"} {
			var exists bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists))
			require.False(t, exists, table)
		}
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('kb_sources') IS NOT NULL`).Scan(&exists))
		require.True(t, exists)
	})
}
