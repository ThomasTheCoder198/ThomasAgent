package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

// The helper matches migrations by file name (goose Source.Path), like the constants of chat_migration_test.go.
const customAppsMigration = "20261031000003_custom_apps.sql"

func TestCustomAppMigration_ImmutableVersionsAndTenantChecks(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	_, err := db.Exec(ctx, `INSERT INTO organizations (id, tenant_id, name, external_parsing, ragx_status) VALUES ('org-a', 'default', 'A', false, 'ready')`)
	require.NoError(t, err)

	_, err = db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES ('11111111-1111-1111-1111-111111111111', 'default', 'sample', 'X')`)
	require.ErrorContains(t, err, "ck_apps_not_platform", "the platform tenant never owns an app")

	_, err = db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES ('11111111-1111-1111-1111-111111111111', 'org-a', 'sample', 'Sample')`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO app_versions (id, tenant_id, app_id, version, manifest, manifest_sha256, base_url)
		VALUES ('22222222-2222-2222-2222-222222222222', 'org-a', '11111111-1111-1111-1111-111111111111', '1.0.0', '{}', 'h', 'https://a.example')`)
	require.NoError(t, err)

	_, err = db.Exec(ctx, `UPDATE app_versions SET base_url = 'https://evil.example' WHERE id = '22222222-2222-2222-2222-222222222222'`)
	require.ErrorContains(t, err, "app_versions rows are immutable")

	_, err = db.Exec(ctx, `INSERT INTO app_versions (id, tenant_id, app_id, version, manifest, manifest_sha256, base_url)
		VALUES ('33333333-3333-3333-3333-333333333333', 'org-a', '11111111-1111-1111-1111-111111111111', '1.0.0', '{}', 'h2', 'https://a.example')`)
	require.Error(t, err, "(app_id, version) is unique")

	_, err = db.Exec(ctx, `UPDATE apps SET deleted_at = now() WHERE id = '11111111-1111-1111-1111-111111111111'`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES ('44444444-4444-4444-4444-444444444444', 'org-a', 'sample', 'Sample 2')`)
	require.NoError(t, err, "a deleted app's slug can be reused")

	_, err = db.Exec(ctx, `INSERT INTO tool_sources (id, tenant_id, kind) VALUES ('55555555-5555-5555-5555-555555555555', 'org-a', 'app')`)
	require.Error(t, err, "an app source needs app_id")

	_, err = db.Exec(ctx, `INSERT INTO tool_sources (id, tenant_id, kind, app_id) VALUES ('55555555-5555-5555-5555-555555555555', 'org-a', 'app', '44444444-4444-4444-4444-444444444444')`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO tools (id, tenant_id, source_id, name, policy, fingerprint) VALUES (gen_random_uuid(), 'org-a', '55555555-5555-5555-5555-555555555555', 't', 'maybe', 'f')`)
	require.Error(t, err, "policy is auto|ask|off")
}

// Composite (id, tenant_id) keys: a child row naming another org's parent is an FK error (rule 11, index Review Focus 7).
func TestCustomAppMigration_CrossTenantRowsAreRejected(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	for _, org := range []string{"org-a", "org-b"} {
		_, err := db.Exec(ctx, `INSERT INTO organizations (id, tenant_id, name, external_parsing, ragx_status) VALUES ($1, 'default', $1, false, 'ready')`, org)
		require.NoError(t, err)
	}
	agentB := seedAgent(t, db, "org-b", "agent-b")
	_, err := db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES ('11111111-1111-1111-1111-111111111111', 'org-a', 'sample', 'Sample')`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO tool_sources (id, tenant_id, kind, app_id) VALUES ('55555555-5555-5555-5555-555555555555', 'org-a', 'app', '11111111-1111-1111-1111-111111111111')`)
	require.NoError(t, err)
	// A second org-a app without a source: tool_sources.app_id is UNIQUE, so reusing app 1111… would fail with 23505, not the FK.
	_, err = db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES ('66666666-6666-6666-6666-666666666666', 'org-a', 'other', 'Other')`)
	require.NoError(t, err)

	for name, stmt := range map[string]string{
		"version of another org's app": `INSERT INTO app_versions (tenant_id, app_id, version, manifest, manifest_sha256, base_url)
			VALUES ('org-b', '11111111-1111-1111-1111-111111111111', '1.0.0', '{}', 'h', 'https://a.example')`,
		"source of another org's app": `INSERT INTO tool_sources (tenant_id, kind, app_id) VALUES ('org-b', 'app', '66666666-6666-6666-6666-666666666666')`,
		"tool of another org's source": `INSERT INTO tools (tenant_id, source_id, name, policy, fingerprint)
			VALUES ('org-b', '55555555-5555-5555-5555-555555555555', 't', 'ask', 'f')`,
		"org-a row on org-b's agent": `INSERT INTO agent_tool_sources (tenant_id, agent_id, source_id)
			VALUES ('org-a', '` + agentB.String() + `', '55555555-5555-5555-5555-555555555555')`,
		"org-b row naming org-a's source": `INSERT INTO agent_tool_sources (tenant_id, agent_id, source_id)
			VALUES ('org-b', '` + agentB.String() + `', '55555555-5555-5555-5555-555555555555')`,
	} {
		_, err := db.Exec(ctx, stmt)
		require.True(t, postgres.IsForeignKeyViolation(err), "%s: %v", name, err)
	}
}

func TestCustomAppMigration_ActiveVersionBelongsToApp(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	for _, org := range []string{"org-a", "org-b"} {
		_, err := db.Exec(ctx, `INSERT INTO organizations (id, tenant_id, name, external_parsing, ragx_status) VALUES ($1, 'default', $1, false, 'ready')`, org)
		require.NoError(t, err)
	}
	_, err := db.Exec(ctx, `INSERT INTO apps (id, tenant_id, slug, name) VALUES
		('11111111-1111-1111-1111-111111111111', 'org-a', 'first', 'First'),
		('22222222-2222-2222-2222-222222222222', 'org-a', 'second', 'Second'),
		('33333333-3333-3333-3333-333333333333', 'org-b', 'third', 'Third')`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO app_versions (id, tenant_id, app_id, version, manifest, manifest_sha256, base_url)
		VALUES ('44444444-4444-4444-4444-444444444444', 'org-a', '11111111-1111-1111-1111-111111111111', '1.0.0', '{}', 'h', 'https://a.example')`)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `UPDATE apps SET active_version_id = '44444444-4444-4444-4444-444444444444' WHERE id = '11111111-1111-1111-1111-111111111111'`)
	require.NoError(t, err, "an app can activate its own version")
	for _, appID := range []string{"22222222-2222-2222-2222-222222222222", "33333333-3333-3333-3333-333333333333"} {
		_, err = db.Exec(ctx, `UPDATE apps SET active_version_id = '44444444-4444-4444-4444-444444444444' WHERE id = $1`, appID)
		require.True(t, postgres.IsForeignKeyViolation(err), "another app's version must be rejected: %v", err)
	}

	tx, err := db.Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	_, err = tx.Exec(ctx, `UPDATE apps SET active_version_id = '55555555-5555-5555-5555-555555555555' WHERE id = '22222222-2222-2222-2222-222222222222'`)
	require.NoError(t, err, "the FK stays deferred until commit")
	_, err = tx.Exec(ctx, `INSERT INTO app_versions (id, tenant_id, app_id, version, manifest, manifest_sha256, base_url)
		VALUES ('55555555-5555-5555-5555-555555555555', 'org-a', '22222222-2222-2222-2222-222222222222', '1.0.0', '{}', 'h', 'https://b.example')`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))
}

func TestCustomAppMigration_DownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t) // migrated to the latest version
	url := pool.Config().ConnString()
	downThroughMigration(t, ctx, url, customAppsMigration) // existing helper in chat_migration_test.go
	var name *string
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('apps')::text`).Scan(&name))
	require.Nil(t, name)
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('apps')::text`).Scan(&name))
	require.NotNil(t, name)
}
