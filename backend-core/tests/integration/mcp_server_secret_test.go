package integration

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const mcpSecretValue = "sk-live-integration-4471"

func (f *mcpFixture) headerServer(t *testing.T, org string) mcpServerView {
	t.Helper()
	body := mcpBody(mcpSlugNotes, mcpPublicURL)
	body["authKind"], body["headerName"] = "header", mcpHeaderField
	return f.create(t, org, body)
}

func secretPath(serverID string) string { return mcpListPath + "/" + serverID + "/secret" }

// headersOf loads the server and asks the service for its dial headers in the org's own context.
func (f *mcpFixture) headersOf(t *testing.T, org, serverID string) (map[string][]string, error) {
	t.Helper()
	ctx := f.orgContext(t, org)
	stored, err := f.mcp.Get(ctx, uuid.MustParse(serverID))
	require.NoError(t, err)
	return f.mcp.HeadersFor(ctx, stored)
}

func TestMCPServerSecret_SetStoresCiphertextUnderTheOrgTenant(t *testing.T) {
	f := newMCPFixture(t)
	server := f.headerServer(t, "org-a")

	res := f.put(t, "org-a", secretPath(server.ID), map[string]any{"value": mcpSecretValue})
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	require.Empty(t, res.Body.String())

	var tenantID string
	var ciphertext []byte
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT s.tenant_id, s.ciphertext FROM secrets s JOIN mcp_servers m ON m.secret_id = s.id AND m.tenant_id = s.tenant_id WHERE m.id = $1`,
		server.ID).Scan(&tenantID, &ciphertext))
	require.Equal(t, f.orgs["org-a"], tenantID, "an org secret lives under the org's tenant, not default")
	require.NotContains(t, string(ciphertext), mcpSecretValue)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]))

	view := decodeData[mcpServerView](t, f.get(t, "org-a", mcpListPath+"/"+server.ID))
	require.True(t, view.HasSecret)
	require.Equal(t, "unknown", view.Status)

	headers, err := f.headersOf(t, "org-a", server.ID)
	require.NoError(t, err)
	require.Equal(t, mcpSecretValue, headers[mcpHeaderField][0])
	require.Contains(t, f.auditActions(t, "org-a"), "mcp.server.secret.set")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%' || $1 || '%'`, mcpSecretValue))
}

func TestMCPServerSecret_ReplaceDeletesTheOldRowAndDeleteDropsTheCurrentOne(t *testing.T) {
	f := newMCPFixture(t)
	server := f.headerServer(t, "org-a")
	require.Equal(t, http.StatusNoContent, f.put(t, "org-a", secretPath(server.ID), map[string]any{"value": "first"}).Code)
	var first uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT secret_id FROM mcp_servers WHERE id = $1`, server.ID).Scan(&first))

	require.Equal(t, http.StatusNoContent, f.put(t, "org-a", secretPath(server.ID), map[string]any{"value": "second"}).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE id = $1`, first), "the replaced secret row is gone")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]))

	headers, err := f.headersOf(t, "org-a", server.ID)
	require.NoError(t, err)
	require.Equal(t, "second", headers[mcpHeaderField][0])

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+server.ID).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]))
}

func TestMCPServerSecret_ValidationAndMissingSecret(t *testing.T) {
	f := newMCPFixture(t)
	server := f.headerServer(t, "org-a")
	for name, value := range map[string]string{"empty": "", "oversized": strings.Repeat("a", mcpmodel.SecretMaxBytes+1), "newline": "a\nb"} {
		res := f.put(t, "org-a", secretPath(server.ID), map[string]any{"value": value})
		require.Equal(t, http.StatusBadRequest, res.Code, name)
	}
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]))

	_, err := f.headersOf(t, "org-a", server.ID)
	require.Equal(t, errors.CodeMCPAuthRequired, errors.CodeOf(err))

	none := f.create(t, "org-a", mcpBody("plain", mcpPublicURL))
	res := f.put(t, "org-a", secretPath(none.ID), map[string]any{"value": "x"})
	require.Equal(t, http.StatusBadRequest, res.Code, "a secret only fits a header server")
}

func TestMCPServerSecret_OtherOrgCannotSetOrReadIt(t *testing.T) {
	f := newMCPFixture(t)
	a := f.headerServer(t, "org-a")
	require.Equal(t, http.StatusNoContent, f.put(t, "org-a", secretPath(a.ID), map[string]any{"value": mcpSecretValue}).Code)

	res := f.put(t, "org-b", secretPath(a.ID), map[string]any{"value": "hijack"})
	require.Equal(t, http.StatusNotFound, res.Code)
	requireErrorCode(t, res, "MCP_SERVER_NOT_FOUND")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]))
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-b"]))

	var secretID uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT secret_id FROM mcp_servers WHERE id = $1`, a.ID).Scan(&secretID))
	orgB := f.orgContext(t, "org-b")
	require.NoError(t, postgres.WithTransaction(orgB, f.pool, func(tx pgx.Tx) error {
		_, err := f.store.Get(orgB, tx, secretID)
		require.ErrorIs(t, err, errors.ErrVaultSecretNotFound, "org B's ctx does not even see A's row")
		return nil
	}))

	// Even the same envelope re-homed to B's tenant does not open: the AAD binds the tenant.
	_, err := f.pool.Exec(t.Context(), `UPDATE mcp_servers SET secret_id = NULL WHERE id = $1`, a.ID)
	require.NoError(t, err)
	_, err = f.pool.Exec(t.Context(), `UPDATE secrets SET tenant_id = $2 WHERE id = $1`, secretID, f.orgs["org-b"])
	require.NoError(t, err)
	require.NoError(t, postgres.WithTransaction(orgB, f.pool, func(tx pgx.Tx) error {
		_, err := f.store.Get(orgB, tx, secretID)
		require.ErrorIs(t, err, errors.ErrVaultDecrypt)
		return nil
	}))
}
