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

const mcpOAuthMigration = "20261102000003_mcp_oauth.sql"

var mcpOAuthTables = []string{"mcp_oauth_clients", "mcp_oauth_tokens", "mcp_oauth_states"}

func seedOAuthServer(t *testing.T, db *pgxpool.Pool, tenant, slug string) string {
	t.Helper()
	source := seedMCPSource(t, db, tenant, "mcp")
	require.NoError(t, insertMCPServer(db, tenant, source, slug, "oauth", nil))
	var id string
	require.NoError(t, db.QueryRow(context.Background(), `SELECT id FROM mcp_servers WHERE source_id = $1`, source).Scan(&id))
	return id
}

func insertOAuthClient(db *pgxpool.Pool, tenant, server string, clientID any) error {
	_, err := db.Exec(context.Background(), `INSERT INTO mcp_oauth_clients (server_id, tenant_id, issuer, authorization_endpoint, token_endpoint, resource, client_id)
		VALUES ($1, $2, 'https://as.example', 'https://as.example/authorize', 'https://as.example/token', 'https://m.example/mcp', $3)`, server, tenant, clientID)
	return err
}

func TestMigrations_MCPOAuth_TenantPinningAndChecks(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	seedMCPOrg(t, db, "org-a")
	seedMCPOrg(t, db, "org-b")
	serverA := seedOAuthServer(t, db, "org-a", "alpha")

	// Metadata can exist before a client id: discovery stores it, registration or the operator fills the id later.
	require.NoError(t, insertOAuthClient(db, "org-a", serverA, nil))
	require.Error(t, insertOAuthClient(db, "org-a", serverA, "x"), "one client row per server")

	// A row of another tenant cannot point at org-a's server (composite key, rule 11).
	serverB := seedOAuthServer(t, db, "org-b", "beta")
	unclaimed := seedOAuthServer(t, db, "org-a", "gamma")
	require.True(t, postgres.IsForeignKeyViolation(insertOAuthClient(db, "org-b", unclaimed, "x")))
	require.NoError(t, insertOAuthClient(db, "org-b", serverB, "x"))

	secret := seedMCPSecret(t, db, "org-a")
	_, err := db.Exec(ctx, `UPDATE mcp_oauth_clients SET client_secret_id = $1 WHERE server_id = $2`, secret, serverA)
	require.ErrorContains(t, err, "ck_mcp_oauth_clients_secret_needs_client", "a secret without a client id is meaningless")

	_, err = db.Exec(ctx, `INSERT INTO mcp_oauth_tokens (server_id, tenant_id, access_secret_id) VALUES ($1, 'org-b', $2)`, serverA, secret)
	require.True(t, postgres.IsForeignKeyViolation(err), "a token row is tenant-pinned like the client row: %v", err)
	_, err = db.Exec(ctx, `INSERT INTO mcp_oauth_tokens (server_id, tenant_id, access_secret_id) VALUES ($1, 'org-a', $2)`, serverA, secret)
	require.NoError(t, err)
}

func TestMigrations_MCPOAuth_StateIsBoundToServerUserAndSecret(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	seedMCPOrg(t, db, "org-a")
	serverA := seedOAuthServer(t, db, "org-a", "alpha")
	secret := seedMCPSecret(t, db, "org-a")
	var user string
	require.NoError(t, db.QueryRow(ctx, `INSERT INTO users (tenant_id, email, password_hash, kind) VALUES ('org-a', 'a@example.com', 'x', 'platform_admin') RETURNING id`).Scan(&user))
	insert := func(state, tenant string) error {
		_, err := db.Exec(ctx, `INSERT INTO mcp_oauth_states (state, tenant_id, server_id, user_id, code_verifier_secret_id, expires_at)
			VALUES ($1, $2, $3, $4, $5, now() + interval '10 minutes')`, state, tenant, serverA, user, secret)
		return err
	}
	require.NoError(t, insert("s1", "org-a"))
	require.Error(t, insert("s1", "org-a"), "a state is unique")
	require.True(t, postgres.IsForeignKeyViolation(insert("s2", "org-b")), "the state's tenant must own the server")

	// Deleting the server removes everything it owned.
	_, err := db.Exec(ctx, `DELETE FROM mcp_servers WHERE id = $1`, serverA)
	require.NoError(t, err)
	var rows int
	require.NoError(t, db.QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_oauth_states) + (SELECT count(*) FROM mcp_oauth_tokens)`).Scan(&rows))
	require.Zero(t, rows)
}

func TestMigrations_MCPOAuth_DownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	db := pgtest.Start(t)
	url := db.Config().ConnString()
	downThroughMigration(t, ctx, url, mcpOAuthMigration)
	for _, table := range mcpOAuthTables {
		var found bool
		require.NoError(t, db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&found))
		require.False(t, found, table)
	}
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	for _, table := range mcpOAuthTables {
		var found bool
		require.NoError(t, db.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&found))
		require.True(t, found, table)
	}
}
