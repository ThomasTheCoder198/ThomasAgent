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

const (
	// Down goes to the step before members rather than "one step", so later migrations do not break the test.
	beforeMembersStep = "20261122000003_google.sql"
)

func insertMemberRow(ctx context.Context, db postgres.DBTX, org, email string, inviter uuid.UUID) error {
	_, err := db.Exec(ctx, `INSERT INTO org_members (tenant_id, email, invited_by, invite_expires_at) VALUES ($1, $2, $3, now() + interval '1 day')`, org, email, inviter)
	return err
}

// Runs on the throwaway container of pgtest, never on a dev database (owner rule).
func TestMembersMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()

	t.Run("up backfills existing users to platform_admin, then forbids a missing kind", func(t *testing.T) {
		require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, beforeMembersStep))
		_, err := pool.Exec(ctx, `INSERT INTO users (tenant_id, email, password_hash) VALUES ('default', 'legacy@example.com', 'hash')`)
		require.NoError(t, err)
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
		var kind string
		require.NoError(t, pool.QueryRow(ctx, `SELECT kind FROM users WHERE email = 'legacy@example.com'`).Scan(&kind))
		require.Equal(t, "platform_admin", kind)

		_, err = pool.Exec(ctx, `INSERT INTO users (tenant_id, email, password_hash) VALUES ('default', 'nokind@example.com', 'hash')`)
		require.Error(t, err, "kind has no default")
		_, err = pool.Exec(ctx, `INSERT INTO users (tenant_id, email, password_hash, kind) VALUES ('default', 'odd@example.com', 'hash', 'root')`)
		require.ErrorContains(t, err, "ck_users_kind")
	})

	t.Run("members have no password and a unique google_sub", func(t *testing.T) {
		member := func(email string, sub any) error {
			_, err := pool.Exec(ctx, `INSERT INTO users (tenant_id, email, kind, google_sub) VALUES ('default', $1, 'member', $2)`, email, sub)
			return err
		}
		require.NoError(t, member("m1@example.com", nil))
		require.NoError(t, member("m2@example.com", nil), "NULL subs do not collide")
		require.NoError(t, member("m3@example.com", "sub-1"))
		require.Error(t, member("m4@example.com", "sub-1"), "google_sub is unique when set")
		_, err := pool.Exec(ctx, `INSERT INTO users (tenant_id, email, kind, password_hash) VALUES ('default', 'm5@example.com', 'member', 'hash')`)
		require.ErrorContains(t, err, "ck_users_member_without_password")
	})

	t.Run("org_members constraints", func(t *testing.T) {
		seedReadyOrg(t, pool, "org-a")
		seedReadyOrg(t, pool, "org-b")
		var inviter uuid.UUID
		require.NoError(t, pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'legacy@example.com'`).Scan(&inviter))

		require.NoError(t, insertMemberRow(ctx, pool, "org-a", "x@example.com", inviter))
		require.Error(t, insertMemberRow(ctx, pool, "org-a", "x@example.com", inviter), "unique (tenant_id, email)")
		require.NoError(t, insertMemberRow(ctx, pool, "org-b", "x@example.com", inviter), "the same email may join another org")
		require.Error(t, insertMemberRow(ctx, pool, "default", "y@example.com", inviter), "never the platform tenant")
		require.True(t, postgres.IsForeignKeyViolation(insertMemberRow(ctx, pool, "no-such-org", "y@example.com", inviter)))
		require.ErrorContains(t, insertMemberRow(ctx, pool, "org-a", "Mixed@Example.com", inviter), "ck_org_members_email_normalized")

		_, err := pool.Exec(ctx, `UPDATE org_members SET status = 'weird' WHERE tenant_id = 'org-a'`)
		require.Error(t, err, "status is invited or active")
		_, err = pool.Exec(ctx, `UPDATE org_members SET email_status = 'weird' WHERE tenant_id = 'org-a'`)
		require.ErrorContains(t, err, "ck_org_members_email_status")
		_, err = pool.Exec(ctx, `UPDATE org_members SET status = 'active' WHERE tenant_id = 'org-a'`)
		require.ErrorContains(t, err, "ck_org_members_active_has_user", "active needs a user and a join time")
		var permissions []string
		require.NoError(t, pool.QueryRow(ctx, `SELECT permissions FROM org_members WHERE tenant_id = 'org-a'`).Scan(&permissions))
		require.Empty(t, permissions)
	})

	t.Run("deleting the org removes its members", func(t *testing.T) {
		_, err := pool.Exec(ctx, `DELETE FROM org_members WHERE tenant_id = 'org-b'`)
		require.NoError(t, err)
	})

	t.Run("down refuses while members exist, then drops everything and up restores it", func(t *testing.T) {
		require.Error(t, postgres.MigrateDownTo(ctx, url, migrations.FS, beforeMembersStep), "members exist: down must not delete their rows")
		var kindColumns int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'users' AND column_name = 'kind'`).Scan(&kindColumns))
		require.Equal(t, 1, kindColumns, "a refused down leaves the schema intact")
		var tableExists bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('org_members') IS NOT NULL`).Scan(&tableExists))
		require.True(t, tableExists, "the whole down step rolled back")

		_, err := pool.Exec(ctx, `DELETE FROM users WHERE kind = 'member'`)
		require.NoError(t, err)
		require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, beforeMembersStep))
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('org_members') IS NOT NULL`).Scan(&exists))
		require.False(t, exists)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) = 0 FROM information_schema.columns WHERE table_name = 'users' AND column_name IN ('kind', 'google_sub')`).Scan(&exists))
		require.True(t, exists)
		var notNull string
		require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_name = 'users' AND column_name = 'password_hash'`).Scan(&notNull))
		require.Equal(t, "NO", notNull)

		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('org_members') IS NOT NULL`).Scan(&exists))
		require.True(t, exists)
	})
}
