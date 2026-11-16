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

const (
	agentMCPKeysMigration = "20261116000001_agent_mcp_keys.sql"
	mcpKeyID              = "33333333-3333-3333-3333-333333333333"
	otherMCPKeyID         = "44444444-4444-4444-4444-444444444444"
	mcpConvID             = "cccccccc-cccc-cccc-cccc-cccccccccccc"
)

func insertMCPKey(ctx context.Context, db postgres.DBTX, id, org, agent, name, hash string) error {
	_, err := db.Exec(ctx, `INSERT INTO agent_mcp_keys (id, tenant_id, agent_id, name, key_prefix, key_hash) VALUES ($1, $2, $3, $4, 'mcp_abcd', $5::bytea)`,
		id, org, agent, name, hash)
	return err
}

// Both directions run on the throwaway container of pgtest, never on a dev database.
func usageKeyIndexExists(ctx context.Context, t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('idx_llm_usage_tenant_mcp_key_created') IS NOT NULL`).Scan(&present))
	return present
}

func TestAgentMCPKeysMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	user := seedUser(t, pool, "owner@test.local")
	agentA := seedAgent(t, pool, "org-a", "A").String()
	agentA2 := seedAgent(t, pool, "org-a", "A2").String()
	agentB := seedAgent(t, pool, "org-b", "B").String()

	t.Run("key table checks", func(t *testing.T) {
		require.Error(t, insertMCPKey(ctx, pool, mcpKeyID, "default", agentA, "k", `\x01`), "the platform tenant never owns a key")
		require.Error(t, insertMCPKey(ctx, pool, mcpKeyID, "org-a", agentB, "k", `\x01`), "an agent of another org is a composite FK error")
		require.NoError(t, insertMCPKey(ctx, pool, mcpKeyID, "org-a", agentA, "ci", `\x01`))
		require.Error(t, insertMCPKey(ctx, pool, otherMCPKeyID, "org-a", agentA, "ci", `\x02`), "names are unique per agent")
		require.Error(t, insertMCPKey(ctx, pool, otherMCPKeyID, "org-a", agentA2, "ci", `\x01`), "the key hash is unique")
		require.NoError(t, insertMCPKey(ctx, pool, otherMCPKeyID, "org-a", agentA2, "ci", `\x02`), "the same name on another agent is fine")
		for name, set := range map[string]string{
			"rate zero":     `rate_per_minute = 0`,
			"rate too high": `rate_per_minute = 601`,
			"cap zero":      `daily_cap_usd = 0`,
			"cap negative":  `daily_cap_usd = -1`,
		} {
			_, err := pool.Exec(ctx, `UPDATE agent_mcp_keys SET `+set+` WHERE id = $1`, mcpKeyID)
			require.Error(t, err, name)
		}
		_, err := pool.Exec(ctx, `UPDATE agent_mcp_keys SET rate_per_minute = 600, daily_cap_usd = 0.0001 WHERE id = $1`, mcpKeyID)
		require.NoError(t, err)
	})

	t.Run("conversation owner check", func(t *testing.T) {
		const insert = `INSERT INTO conversations (id, tenant_id, agent_id, user_id, channel, mcp_key_id) VALUES ($1, 'org-a', $2, $3, $4, $5)`
		_, err := pool.Exec(ctx, insert, mcpConvID, agentA, nil, "mcp", nil)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "an mcp conversation needs a key")
		_, err = pool.Exec(ctx, insert, mcpConvID, agentA, user, "mcp", mcpKeyID)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "an mcp conversation has no user")
		_, err = pool.Exec(ctx, insert, mcpConvID, agentA, user, "app", mcpKeyID)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "an app conversation has no key")
		_, err = pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, channel, mcp_key_id) VALUES ($1, 'org-b', $2, 'mcp', $3)`, mcpConvID, agentB, mcpKeyID)
		require.True(t, postgres.IsForeignKeyViolation(err), "a key of another tenant: %v", err)
		_, err = pool.Exec(ctx, insert, mcpConvID, agentA, nil, "email", nil)
		require.ErrorContains(t, err, "ck_conversations_channel")

		_, err = pool.Exec(ctx, insert, mcpConvID, agentA, nil, "mcp", mcpKeyID)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES (gen_random_uuid(), 'org-a', $1, $2)`, agentA, user)
		require.NoError(t, err, "channel defaults to app, so the existing insert paths are unchanged")
	})

	t.Run("llm_usage column carries no foreign key", func(t *testing.T) {
		var fks, columns int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'llm_usage'::regclass AND contype = 'f'`).Scan(&fks))
		require.Zero(t, fks, "deleting a key must never delete cost rows")
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'llm_usage' AND column_name = 'mcp_key_id'`).Scan(&columns))
		require.Equal(t, 1, columns)
		require.True(t, usageKeyIndexExists(ctx, t, pool), "the per-key daily usage query is indexed")
	})

	t.Run("down refuses while an mcp conversation exists, then restores the schema", func(t *testing.T) {
		require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, agentMCPKeysMigration))
		err := postgres.Migrate(ctx, url, migrations.FS, postgres.Down)
		require.ErrorContains(t, err, "mcp conversations exist")
		_, err = pool.Exec(ctx, `DELETE FROM conversations WHERE channel = 'mcp'`)
		require.NoError(t, err)
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Down))

		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('agent_mcp_keys') IS NOT NULL`).Scan(&present))
		require.False(t, present)
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE column_name = 'mcp_key_id' AND table_name IN ('conversations', 'llm_usage')`).Scan(&columns))
		require.Zero(t, columns)
		require.False(t, usageKeyIndexExists(ctx, t, pool), "down drops the usage index")
		_, err = pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id, channel) VALUES (gen_random_uuid(), 'org-a', $1, $2, 'mcp')`, agentA, user)
		require.ErrorContains(t, err, "ck_conversations_channel", "the old channel check is back")
	})

	t.Run("up again", func(t *testing.T) {
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
		var def string
		require.NoError(t, pool.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'ck_conversations_channel_owner'`).Scan(&def))
		require.Contains(t, def, "mcp_key_id IS NOT NULL")
		t.Log("ck_conversations_channel_owner: " + def)
	})
}
