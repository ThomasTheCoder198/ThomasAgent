package integration

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const agentAttachmentPolicyMigration = "20261122000002_agent_attachment_policy.sql"

func TestAgentHTTP_AttachmentPolicy(t *testing.T) {
	f := newAgentFixture(t)
	kb := uuid.New()
	f.ragx.setResponder(kbResponder(map[uuid.UUID]string{kb: "Hợp đồng"}))
	base := "/api/v1/orgs/org-a/agents"

	res := send(f.router, http.MethodPost, base, `{"name":"A","kbId":"`+kb.String()+`"}`, nil)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	agent := dataOf(t, res)
	require.Equal(t, "auto", agent["attachmentPolicy"], "omitted means auto")
	id := agent["id"].(string)

	res = send(f.router, http.MethodPatch, base+"/"+id, `{"attachmentPolicy":"always_extract"}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, "always_extract", dataOf(t, res)["attachmentPolicy"])

	res = send(f.router, http.MethodPatch, base+"/"+id, `{"name":"B"}`, nil)
	require.Equal(t, "always_extract", dataOf(t, res)["attachmentPolicy"], "an absent field keeps the policy")

	res = send(f.router, http.MethodPatch, base+"/"+id, `{"attachmentPolicy":"sometimes"}`, nil)
	require.Equal(t, http.StatusBadRequest, res.Code)
	require.Equal(t, "VALIDATION_FAILED", errorOf(t, res)["code"])

	res = send(f.router, http.MethodPost, base, `{"name":"C","kbId":"`+kb.String()+`","attachmentPolicy":"native_when_supported"}`, nil)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	require.Equal(t, "native_when_supported", dataOf(t, res)["attachmentPolicy"])

	res = send(f.router, http.MethodGet, base+"/"+id, "", nil)
	require.Equal(t, "always_extract", dataOf(t, res)["attachmentPolicy"])
}

// Both directions run on the throwaway container of pgtest, never on a dev database (owner rule).
func TestAgentAttachmentPolicyMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()
	seedReadyOrg(t, pool, "org-a")
	agent := seedAgent(t, pool, "org-a", "A")

	policy := func() string {
		var value string
		require.NoError(t, pool.QueryRow(ctx, `SELECT attachment_policy FROM agents WHERE id = $1`, agent).Scan(&value))
		return value
	}
	require.Equal(t, "auto", policy(), "an Agent written without a policy reads auto")
	_, err := pool.Exec(ctx, `UPDATE agents SET attachment_policy = 'nope' WHERE id = $1`, agent)
	require.ErrorContains(t, err, "ck_agents_attachment_policy")

	require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, agentAttachmentPolicyMigration))
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Down))
	var column bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'agents' AND column_name = 'attachment_policy')`).Scan(&column))
	require.False(t, column)

	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	require.Equal(t, "auto", policy(), "up again restores the column with the default")
}
