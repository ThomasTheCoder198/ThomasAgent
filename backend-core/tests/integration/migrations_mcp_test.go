package integration

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const mcpComposioMigration = "20261102000001_mcp_composio.sql"

func seedMCPOrg(t *testing.T, db *pgxpool.Pool, id string) {
	t.Helper()
	_, err := db.Exec(context.Background(), `INSERT INTO organizations (id, tenant_id, name, external_parsing, ragx_status) VALUES ($1, 'default', $1, false, 'ready')`, id)
	require.NoError(t, err)
}

func seedMCPSource(t *testing.T, db *pgxpool.Pool, tenant, kind string) string {
	t.Helper()
	var id string
	require.NoError(t, db.QueryRow(context.Background(), `INSERT INTO tool_sources (tenant_id, kind) VALUES ($1, $2) RETURNING id`, tenant, kind).Scan(&id))
	return id
}

func seedMCPSecret(t *testing.T, db *pgxpool.Pool, tenant string) string {
	t.Helper()
	var id string
	require.NoError(t, db.QueryRow(context.Background(), `INSERT INTO secrets (id, tenant_id, key_id, nonce, ciphertext)
		VALUES (gen_random_uuid(), $1, 'k', '\x00', '\x00') RETURNING id`, tenant).Scan(&id))
	return id
}

func insertMCPServer(db *pgxpool.Pool, tenant, source, slug, authKind string, header any) error {
	_, err := db.Exec(context.Background(), `INSERT INTO mcp_servers (tenant_id, source_id, slug, name, url, transport, auth_kind, header_name)
		VALUES ($1, $2, $3, 'N', 'https://m.example/mcp', 'streamable_http', $4, $5)`, tenant, source, slug, authKind, header)
	return err
}

func TestMigrations_MCP_ConstraintsHold(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	seedMCPOrg(t, db, "org-a")
	seedMCPOrg(t, db, "org-b")

	// CHECK runs before the deferred-to-row-end FK triggers, so a random source id is enough here.
	require.ErrorContains(t, insertMCPServer(db, "default", "11111111-1111-1111-1111-111111111111", "sample", "none", nil), "ck_mcp_servers_not_platform")

	for _, slug := range []string{"A1", "1ab", "a", "abcdefghijklmnopqrstu", "a_b"} {
		src := seedMCPSource(t, db, "org-a", "mcp")
		require.ErrorContains(t, insertMCPServer(db, "org-a", src, slug, "none", nil), "ck_mcp_servers_slug", slug)
	}

	srcA := seedMCPSource(t, db, "org-a", "mcp")
	require.NoError(t, insertMCPServer(db, "org-a", srcA, "sample", "none", nil))
	srcDup := seedMCPSource(t, db, "org-a", "mcp")
	require.ErrorContains(t, insertMCPServer(db, "org-a", srcDup, "sample", "none", nil), "uq_mcp_servers_tenant_slug")
	srcB := seedMCPSource(t, db, "org-b", "mcp")
	require.NoError(t, insertMCPServer(db, "org-b", srcB, "sample", "none", nil), "the slug is per tenant")
	_, err := db.Exec(ctx, `UPDATE mcp_servers SET deleted_at = now() WHERE source_id = $1`, srcA)
	require.NoError(t, err)
	require.NoError(t, insertMCPServer(db, "org-a", srcDup, "sample", "none", nil), "a soft-deleted slug can be reused")

	for name, stmt := range map[string]string{
		"transport": `UPDATE mcp_servers SET transport = 'ws' WHERE source_id = $1`,
		"status":    `UPDATE mcp_servers SET status = 'weird' WHERE source_id = $1`,
		"auth_kind": `UPDATE mcp_servers SET auth_kind = 'basic', header_name = NULL WHERE source_id = $1`,
	} {
		_, err = db.Exec(ctx, stmt, srcB)
		require.ErrorContains(t, err, "ck_mcp_servers_"+name, name)
	}

	// header_name iff auth_kind = 'header'.
	src1 := seedMCPSource(t, db, "org-a", "mcp")
	require.ErrorContains(t, insertMCPServer(db, "org-a", src1, "hdr", "header", nil), "ck_mcp_servers_header_name")
	require.ErrorContains(t, insertMCPServer(db, "org-a", src1, "hdr", "none", "X-Api-Key"), "ck_mcp_servers_header_name")
	require.NoError(t, insertMCPServer(db, "org-a", src1, "hdr", "header", "X-Api-Key"))

	// Another org's source cannot back a server (composite key).
	srcOther := seedMCPSource(t, db, "org-b", "mcp")
	require.True(t, postgres.IsForeignKeyViolation(insertMCPServer(db, "org-a", srcOther, "other", "none", nil)))
}

func TestMigrations_MCP_SourceDeleteCascadesAndToolDefaults(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	seedMCPOrg(t, db, "org-a")

	src := seedMCPSource(t, db, "org-a", "mcp")
	require.NoError(t, insertMCPServer(db, "org-a", src, "cascade", "none", nil))
	_, err := db.Exec(ctx, `INSERT INTO tools (tenant_id, source_id, name, policy, fingerprint) VALUES ('org-a', $1, 'echo', 'ask', 'fp')`, src)
	require.NoError(t, err)
	var desc string
	var schema, annotations *string
	var needsReview bool
	require.NoError(t, db.QueryRow(ctx, `SELECT description, input_schema::text, annotations::text, needs_review FROM tools WHERE source_id = $1`, src).
		Scan(&desc, &schema, &annotations, &needsReview))
	require.Equal(t, "", desc)
	require.Nil(t, schema, "App-style rows keep a NULL input_schema")
	require.Nil(t, annotations)
	require.False(t, needsReview)

	_, err = db.Exec(ctx, `DELETE FROM tool_sources WHERE id = $1`, src)
	require.NoError(t, err)
	var servers, tools int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM mcp_servers`).Scan(&servers))
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM tools`).Scan(&tools))
	require.Zero(t, servers)
	require.Zero(t, tools)
}

func TestMigrations_MCP_ComposioConnectionIsOnePerTenant(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	seedMCPOrg(t, db, "org-a")
	seedMCPOrg(t, db, "org-b")
	secret := seedMCPSecret(t, db, "org-a")
	src1 := seedMCPSource(t, db, "org-a", "composio")
	src2 := seedMCPSource(t, db, "org-a", "composio")
	insert := func(tenant, source string) error {
		_, err := db.Exec(ctx, `INSERT INTO composio_connections (tenant_id, source_id, secret_id, status) VALUES ($1, $2, $3, 'connected')`, tenant, source, secret)
		return err
	}
	require.NoError(t, insert("org-a", src1))
	require.Error(t, insert("org-a", src2), "one row per tenant")
	err := insert("org-b", seedMCPSource(t, db, "org-a", "composio"))
	require.True(t, postgres.IsForeignKeyViolation(err), "another org source is rejected: %v", err)

	var toolkits, sessionToolkits []string
	require.NoError(t, db.QueryRow(ctx, `SELECT toolkits, session_toolkits FROM composio_connections WHERE tenant_id = 'org-a'`).Scan(&toolkits, &sessionToolkits))
	require.Empty(t, toolkits)
	require.Empty(t, sessionToolkits)

	_, err = db.Exec(ctx, `INSERT INTO tools (tenant_id, source_id, name, policy, fingerprint) VALUES ('org-a', $1, 'COMPOSIO_SEARCH_TOOLS', 'ask', 'fp')`, src1)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `DELETE FROM tool_sources WHERE id = $1`, src1)
	require.NoError(t, err)
	var rows int
	require.NoError(t, db.QueryRow(ctx, `SELECT (SELECT count(*) FROM composio_connections) + (SELECT count(*) FROM tools)`).Scan(&rows))
	require.Zero(t, rows)
}

func TestMigrations_MCP_NeedsReviewIndexExists(t *testing.T) {
	db := pgtest.Start(t)
	var def string
	require.NoError(t, db.QueryRow(context.Background(), `SELECT indexdef FROM pg_indexes WHERE indexname = 'idx_tools_needs_review'`).Scan(&def))
	require.Contains(t, def, "WHERE needs_review")
}

func TestMigrations_MCP_DownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	url := db.Config().ConnString()
	downThroughMigration(t, ctx, url, mcpComposioMigration)
	for _, table := range []string{"mcp_servers", "composio_connections"} {
		var found bool
		require.NoError(t, db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&found))
		require.False(t, found, table)
	}
	var cols int
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'tools' AND column_name IN ('description','input_schema','annotations','needs_review','missing')`).Scan(&cols))
	require.Zero(t, cols)
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	require.NoError(t, db.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'tools' AND column_name IN ('description','input_schema','annotations','needs_review','missing')`).Scan(&cols))
	require.Equal(t, 5, cols, "the up migration brings back every tool column, missing included")
}

func TestMigrations_MCP_MissingDefaultsToFalse(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	seedMCPOrg(t, db, "org-m")
	src := seedMCPSource(t, db, "org-m", "mcp")
	var missing bool
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO tools (id, tenant_id, source_id, name, policy, fingerprint) VALUES (gen_random_uuid(), 'org-m', $1, 't', 'ask', 'fp') RETURNING missing`, src).Scan(&missing))
	require.False(t, missing, "a stored tool is listed until a sync says otherwise")
}
