package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// seedReadyOrg inserts a provisioned organization row directly, so chat tests need no ragx provision call.
func seedReadyOrg(t *testing.T, pool *pgxpool.Pool, id string) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `INSERT INTO organizations (id, tenant_id, name, external_parsing, ragx_status, settings_synced)
		VALUES ($1, $2, $1, false, 'ready', true)`, id, tenant.PlatformID)
	require.NoError(t, err)
}

// seedUser inserts a platform user and returns its id; conversations reference users.
func seedUser(t *testing.T, pool *pgxpool.Pool, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, pool.QueryRow(context.Background(), `INSERT INTO users (tenant_id, email, password_hash, kind) VALUES ($1, $2, 'x', 'platform_admin') RETURNING id`,
		tenant.PlatformID, email).Scan(&id))
	return id
}

// seedRun inserts a run with the status the test names, in a conversation of its own: it creates the org when missing
// (so two calls with different orgs work), then an agent, the conversation owner, the conversation and the run row.
func seedRun(t *testing.T, pool *pgxpool.Pool, orgID, status string) (runID, conversationID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE id = $1)`, orgID).Scan(&exists))
	if !exists {
		seedReadyOrg(t, pool, orgID)
	}
	agentID := seedAgent(t, pool, orgID, "agent-"+uuid.NewString())
	userID := seedUser(t, pool, uuid.NewString()+"@test.local")
	conversationID, runID = uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES ($1, $2, $3, $4)`,
		conversationID, orgID, agentID, userID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO runs (id, tenant_id, conversation_id, assistant_message_id, status, deadline_at, request_id)
		VALUES ($1, $2, $3, $4, $5, now() + interval '5 minutes', 'req_abcdefgh')`, runID, orgID, conversationID, "m-"+runID.String(), status)
	require.NoError(t, err)
	return runID, conversationID
}

func orgContext(orgID string) context.Context {
	return tenant.WithID(context.Background(), orgID)
}

func conversationContext(orgID string, userID uuid.UUID) context.Context {
	return authmiddleware.WithUser(orgContext(orgID), authmodel.User{ID: userID})
}
