package postgres

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const postgresImage = "postgres:18.6-alpine"

// Migrations the Down-step tests roll back through. Naming them (instead of counting Down calls) keeps the
// tests valid when a newer migration is appended.
const (
	tenantContextMigration     = "20261004000002_tenant_context_required.sql"
	identityHardeningMigration = "20261004000001_identity_hardening.sql"
	vaultAADVersionMigration   = "20261005000001_vault_aad_version.sql"
	requestIDColumnsMigration  = "20261006000001_request_id_columns.sql"
	dropTraceColumnsMigration  = "20261007000001_drop_trace_columns.sql"
	organizationsMigration     = "20261010000001_organizations.sql"
	platformMigration          = "20261003000001_platform.sql"
	identityRegistryMigration  = "20261003000002_identity_registry.sql"
	orgSettingsMigration       = "20261015000001_org_settings_version.sql"
	agentsChatMigration        = "20261017000001_agents_chat.sql"
	retentionIndexMigration    = "20261018000001_conversations_retention_index.sql"
	outboxTraceparentMigration = "20261018000002_outbox_traceparent.sql"
	runsLeaseMigration         = "20261018000003_runs_lease.sql"
	runsModelMigration         = "20261019000001_runs_model_locale.sql"
	usageLedgerMigration       = "20261021000001_llm_usage_budget.sql"
)

// migrateDownThrough rolls newer migrations back by target, then removes the named migration.
func migrateDownThrough(t *testing.T, url, name string) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, MigrateDownTo(ctx, url, migrations.FS, name))
	require.NoError(t, Migrate(ctx, url, migrations.FS, Down))
}

func embeddedMigrationCount(t *testing.T) int {
	t.Helper()
	files, err := fs.Glob(migrations.FS, "*.sql")
	require.NoError(t, err)
	return len(files)
}

func TestMigrationUpgradesExistingIdentitySchema(t *testing.T) {
	url := startPostgres(t)
	legacy := fstest.MapFS{}
	for _, name := range []string{"20261003000001_platform.sql", "20261003000002_identity_registry.sql"} {
		raw, err := fs.ReadFile(migrations.FS, name)
		require.NoError(t, err)
		legacy[name] = &fstest.MapFile{Data: raw}
	}
	require.NoError(t, Migrate(t.Context(), url, legacy, Up))
	pool, err := Open(t.Context(), url)
	require.NoError(t, err)
	defer pool.Close()
	var userID string
	require.NoError(t, pool.QueryRow(t.Context(), `INSERT INTO users (email,password_hash) VALUES ('old@example.com','hash') RETURNING id`).Scan(&userID))
	require.NoError(t, Migrate(t.Context(), url, migrations.FS, Up))
	_, err = pool.Exec(t.Context(), `INSERT INTO sessions (tenant_id,user_id,token_hash,csrf_token,expires_at) VALUES ('other',$1,'token','csrf',now()+interval '1 hour')`, userID)
	require.Error(t, err, "an upgrade must reject a session referencing another tenant's user")
}

func startPostgres(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	c, err := tcpostgres.Run(ctx, postgresImage,
		tcpostgres.WithDatabase("thomas"), tcpostgres.WithUsername("thomas"), tcpostgres.WithPassword("thomas"),
		tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Terminate(context.Background()) })
	url, err := c.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	return url
}

func TestMigrate_UpAndDown(t *testing.T) {
	url := startPostgres(t)
	ctx := context.Background()
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))

	pool, err := Open(ctx, url)
	require.NoError(t, err)
	defer pool.Close()
	var n int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n))
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM organizations").Scan(&n))
	var traceColumns int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE (table_name = 'outbox' AND column_name = 'trace_parent') OR (table_name = 'audit_events' AND column_name = 'trace_id')`).Scan(&traceColumns))
	require.Zero(t, traceColumns, "the contract step removed the old trace columns")
	_, err = pool.Exec(ctx, `INSERT INTO outbox (tenant_id,topic,payload,request_id)
		VALUES ('default','thomas.ingest.requested','{}','req_m052migration-0001')`)
	require.NoError(t, err)

	traceparentColumn := func() bool {
		var found bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
			WHERE table_name = 'outbox' AND column_name = 'traceparent')`).Scan(&found))
		return found
	}
	require.True(t, traceparentColumn(), "the outbox traceparent migration adds the column")

	runLeaseColumns := func() int {
		var count int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'runs'
			AND column_name IN ('lease_owner', 'lease_token', 'lease_until', 'request_id')`).Scan(&count))
		return count
	}
	require.Equal(t, 4, runLeaseColumns(), "the run lease migration adds the lease columns and the request id")

	runModelColumns := func() int {
		var count int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'runs'
			AND column_name IN ('requested_model_id', 'locale')`).Scan(&count))
		return count
	}
	require.Equal(t, 2, runModelColumns(), "the run model migration adds the requested model and the locale")

	// Each rollback targets its migration explicitly so newer migrations do not change these assertions.
	migrateDownThrough(t, url, usageLedgerMigration)
	require.Equal(t, 2, runModelColumns(), "the first Down removes only the usage ledger")
	migrateDownThrough(t, url, runsModelMigration)
	require.Zero(t, runModelColumns(), "the second Down removes the run model columns")
	require.Equal(t, 4, runLeaseColumns())
	migrateDownThrough(t, url, runsLeaseMigration)
	require.Zero(t, runLeaseColumns(), "the next Down removes the run lease columns")
	require.True(t, traceparentColumn())
	migrateDownThrough(t, url, outboxTraceparentMigration)
	require.False(t, traceparentColumn(), "the next Down removes the outbox traceparent column")
	migrateDownThrough(t, url, retentionIndexMigration)
	migrateDownThrough(t, url, agentsChatMigration)
	var agentsExist bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('agents') IS NOT NULL`).Scan(&agentsExist))
	require.False(t, agentsExist, "rolling back the agents/chat migration removes its tables")
	var versionColumns int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM organizations`).Scan(&n), "organizations survive the agents/chat rollback")
	migrateDownThrough(t, url, orgSettingsMigration)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name='organizations' AND column_name='settings_version'`).Scan(&versionColumns))
	require.Zero(t, versionColumns)
	migrateDownThrough(t, url, organizationsMigration)
	require.Error(t, pool.QueryRow(ctx, "SELECT count(*) FROM organizations").Scan(&n))
	migrateDownThrough(t, url, dropTraceColumnsMigration)
	var requestID, traceParent string
	require.NoError(t, pool.QueryRow(ctx, `SELECT request_id,trace_parent FROM outbox`).Scan(&requestID, &traceParent))
	require.Equal(t, "req_m052migration-0001", requestID)
	require.Empty(t, traceParent)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE (table_name = 'outbox' AND column_name = 'trace_parent') OR (table_name = 'audit_events' AND column_name = 'trace_id')`).Scan(&traceColumns))
	require.Equal(t, 2, traceColumns)
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n), "platform tables survive the first Down")
	migrateDownThrough(t, url, requestIDColumnsMigration)
	migrateDownThrough(t, url, vaultAADVersionMigration)
	migrateDownThrough(t, url, tenantContextMigration)
	migrateDownThrough(t, url, identityHardeningMigration)
	migrateDownThrough(t, url, identityRegistryMigration)
	migrateDownThrough(t, url, platformMigration)
	err = pool.QueryRow(ctx, "SELECT count(*) FROM outbox").Scan(&n)
	require.Error(t, err)
}

func TestMigrate_UpFailsOnBrokenMigration(t *testing.T) {
	url := startPostgres(t)
	broken := fstest.MapFS{
		"20260101000001_ok.sql":     {Data: []byte("-- +goose Up\nCREATE TABLE a (id int);\n-- +goose Down\nDROP TABLE a;\n")},
		"20260101000002_broken.sql": {Data: []byte("-- +goose Up\nCREATE TABLE b (id nonexistent_type);\n-- +goose Down\nDROP TABLE b;\n")},
	}
	err := Migrate(context.Background(), url, broken, Up)
	require.Error(t, err)
}

func TestMigrationStatuses_ReturnsMigrationStates(t *testing.T) {
	url := startPostgres(t)
	ctx := context.Background()
	total := embeddedMigrationCount(t)
	statuses, err := MigrationStatuses(ctx, url, migrations.FS)
	require.NoError(t, err)
	require.Len(t, statuses, total)
	require.EqualValues(t, 20261003000001, statuses[0].Source.Version)
	require.Equal(t, "20261003000001_platform.sql", statuses[0].Source.Path)
	require.EqualValues(t, 20261003000002, statuses[1].Source.Version)
	require.Equal(t, "20261003000002_identity_registry.sql", statuses[1].Source.Path)
	require.EqualValues(t, 20261004000002, statuses[3].Source.Version)
	require.Equal(t, "20261004000002_tenant_context_required.sql", statuses[3].Source.Path)
	require.EqualValues(t, 20261005000001, statuses[4].Source.Version)
	require.Equal(t, "20261005000001_vault_aad_version.sql", statuses[4].Source.Path)
	require.EqualValues(t, 20261006000001, statuses[5].Source.Version)
	require.Equal(t, "20261006000001_request_id_columns.sql", statuses[5].Source.Path)
	require.EqualValues(t, 20261007000001, statuses[6].Source.Version)
	require.Equal(t, "20261007000001_drop_trace_columns.sql", statuses[6].Source.Path)
	require.EqualValues(t, 20261010000001, statuses[7].Source.Version)
	require.Equal(t, "20261010000001_organizations.sql", statuses[7].Source.Path)
	require.EqualValues(t, 20261015000001, statuses[8].Source.Version)
	require.Equal(t, "20261015000001_org_settings_version.sql", statuses[8].Source.Path)
	require.EqualValues(t, 20261017000001, statuses[9].Source.Version)
	require.Equal(t, "20261017000001_agents_chat.sql", statuses[9].Source.Path)

	for _, status := range statuses {
		require.Equal(t, goose.StatePending, status.State)
	}

	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	statuses, err = MigrationStatuses(ctx, url, migrations.FS)
	require.NoError(t, err)
	require.Len(t, statuses, total)
	for _, status := range statuses {
		require.Equal(t, goose.StateApplied, status.State)
	}
	pool, err := Open(ctx, url)
	require.NoError(t, err)
	var versionDefault string
	require.NoError(t, pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns WHERE table_name = 'organizations' AND column_name = 'settings_version'`).Scan(&versionDefault))
	require.Equal(t, "1", versionDefault)
	pool.Close()

	require.NoError(t, Migrate(ctx, url, migrations.FS, Down))
	statuses, err = MigrationStatuses(ctx, url, migrations.FS)
	require.NoError(t, err)
	require.Len(t, statuses, total)
	for _, status := range statuses[:total-1] {
		require.Equal(t, goose.StateApplied, status.State)
	}
	require.Equal(t, goose.StatePending, statuses[total-1].State)
}

func TestTenantMigrationRequiresExplicitTenantAndRestoresDefaultsOnDown(t *testing.T) {
	url := startPostgres(t)
	ctx := t.Context()
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	pool, err := Open(ctx, url)
	require.NoError(t, err)
	defer pool.Close()
	for _, table := range []string{"outbox", "audit_events", "users", "sessions", "secrets", "providers", "models", "model_roles"} {
		var absent bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT column_default IS NULL FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name='tenant_id'`, table).Scan(&absent))
		require.True(t, absent, table+" must not silently select platform tenant")
	}
	_, err = pool.Exec(ctx, `INSERT INTO users (email,password_hash) VALUES ('missing@example.com','hash')`)
	require.Error(t, err)
	migrateDownThrough(t, url, tenantContextMigration)
	_, err = pool.Exec(ctx, `INSERT INTO users (email,password_hash) VALUES ('legacy@example.com','hash')`)
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	var scope string
	require.NoError(t, pool.QueryRow(ctx, `SELECT tenant_id FROM users WHERE email='legacy@example.com'`).Scan(&scope))
	require.Equal(t, "default", scope)
}

func TestHardeningUpDownUpPreservesSeededBoundCiphertext(t *testing.T) {
	url := startPostgres(t)
	ctx := t.Context()
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	pool, err := Open(ctx, url)
	require.NoError(t, err)
	defer pool.Close()
	block, err := aes.NewCipher(bytes.Repeat([]byte{1}, 32))
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	nonce := bytes.Repeat([]byte{2}, 12)
	aad := []byte("other:11111111-1111-1111-1111-111111111111:v1")
	sealed := gcm.Seal(nil, nonce, []byte("seeded-provider-secret"), aad)
	_, err = pool.Exec(ctx, `INSERT INTO secrets (tenant_id,id,key_id,nonce,ciphertext,aad_version) VALUES ('other','11111111-1111-1111-1111-111111111111','v1',$1,$2,2)`, nonce, sealed)
	require.NoError(t, err)
	migrateDownThrough(t, url, identityHardeningMigration)
	var version int
	var storedNonce, storedCiphertext []byte
	require.NoError(t, pool.QueryRow(ctx, `SELECT aad_version,nonce,ciphertext FROM secrets WHERE id='11111111-1111-1111-1111-111111111111'`).Scan(&version, &storedNonce, &storedCiphertext))
	require.Equal(t, 2, version, "down must not erase the AAD format marker")
	plain, err := gcm.Open(nil, storedNonce, storedCiphertext, aad)
	require.NoError(t, err)
	require.Equal(t, "seeded-provider-secret", string(plain))
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	require.NoError(t, pool.QueryRow(ctx, `SELECT aad_version,nonce,ciphertext FROM secrets WHERE id='11111111-1111-1111-1111-111111111111'`).Scan(&version, &storedNonce, &storedCiphertext))
	require.Equal(t, 2, version)
	plain, err = gcm.Open(nil, storedNonce, storedCiphertext, aad)
	require.NoError(t, err)
	require.Equal(t, "seeded-provider-secret", string(plain))
}

func TestOpen_FailsFastOnBadURL(t *testing.T) {
	_, err := Open(context.Background(), "postgres://nobody:nothing@127.0.0.1:1/none?connect_timeout=1")
	require.Error(t, err)
}

func TestIdentityRegistryTablesExist(t *testing.T) {
	url := startPostgres(t)
	ctx := context.Background()
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	pool, err := Open(ctx, url)
	require.NoError(t, err)
	defer pool.Close()
	for _, table := range []string{"users", "sessions", "secrets", "providers", "models", "model_roles"} {
		var exists bool
		require.NoError(t, pool.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&exists))
		require.True(t, exists, table)
	}
}

func TestStructuredAADMigrationUpDownUpPreservesVersionThree(t *testing.T) {
	url := startPostgres(t)
	ctx := t.Context()
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	pool, err := Open(ctx, url)
	require.NoError(t, err)
	defer pool.Close()
	_, err = pool.Exec(ctx, `INSERT INTO secrets (tenant_id,id,key_id,nonce,ciphertext,aad_version) VALUES ('default','11111111-1111-1111-1111-111111111111','v1',$1,$2,3)`, []byte("nonce"), []byte("ciphertext"))
	require.NoError(t, err, "new envelopes require an expanded version constraint")
	migrateDownThrough(t, url, vaultAADVersionMigration)
	var version int
	var nonce, ciphertext []byte
	require.NoError(t, pool.QueryRow(ctx, `SELECT aad_version,nonce,ciphertext FROM secrets WHERE id='11111111-1111-1111-1111-111111111111'`).Scan(&version, &nonce, &ciphertext))
	require.Equal(t, 3, version)
	require.Equal(t, []byte("nonce"), nonce)
	require.Equal(t, []byte("ciphertext"), ciphertext)
	require.NoError(t, Migrate(ctx, url, migrations.FS, Up))
	_, err = pool.Exec(ctx, `UPDATE secrets SET aad_version=4 WHERE id='11111111-1111-1111-1111-111111111111'`)
	require.Error(t, err, "unknown AAD versions must remain constrained")
}
