package integration

import (
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const mcpRefreshRequestID = "job_refresh01"

// TestMCPRefreshJob_RefreshesEveryLiveServerInItsOwnTenant runs the real job over the real repository, sync service,
// dialer and database: a soft-deleted server is skipped, a dead one is recorded unreachable without stopping the
// next, and each org's tools land under that org only.
func TestMCPRefreshJob_RefreshesEveryLiveServerInItsOwnTenant(t *testing.T) {
	live := newMCPToolServer(t)
	live.set(mcpV1Tools()...)
	dead := newMCPToolServer(t)
	f := newMCPFixture(t, live.host(), dead.host())
	a := f.create(t, "org-a", mcpBody("alpha", live.mcpURL()))
	b := f.create(t, "org-b", mcpBody("beta", live.mcpURL()))
	gone := f.create(t, "org-a", mcpBody("gone", live.mcpURL()))
	down := f.create(t, "org-b", mcpBody("down", dead.mcpURL()))
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+gone.ID).Code)
	dead.Close()

	job := mcpservice.NewMCPRefreshJob(mcprepository.NewMCPRefreshRepo(), f.pool, f.sync, slog.New(slog.DiscardHandler), time.Now)
	ctx := requestid.NewContext(tenant.WithID(t.Context(), tenant.PlatformID), mcpRefreshRequestID)
	count, err := job.Run(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)

	for _, server := range []mcpServerView{a, b} {
		status, _, checked := f.serverStatus(t, server.ID)
		require.Equal(t, "ok", status)
		require.True(t, checked)
	}
	require.Equal(t, 3, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1 AND tenant_id = $2`, a.SourceID, f.orgs["org-a"]))
	require.Equal(t, 3, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1 AND tenant_id = $2`, b.SourceID, f.orgs["org-b"]))
	status, code, _ := f.serverStatus(t, down.ID)
	require.Equal(t, []string{"unreachable", "MCP_UNAVAILABLE"}, []string{status, code})
	_, _, checked := f.serverStatus(t, gone.ID)
	require.False(t, checked, "a deleted server is never probed")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM tools WHERE source_id = $1`, gone.SourceID))
}

// TestMCPRefreshCandidates_SkipOAuthServersThatNeedAuthorization is the R10 skip rule on the real repository: an OAuth
// server in auth_required has no grant to probe with, while the same status on a header server (a rotated key the
// operator may have fixed) and an OAuth server in any other status stay in the list.
func TestMCPRefreshCandidates_SkipOAuthServersThatNeedAuthorization(t *testing.T) {
	live := newMCPToolServer(t)
	f := newMCPFixture(t, live.host())
	oauthBody := mcpBody("oauthone", live.mcpURL())
	oauthBody["authKind"] = "oauth"
	needsAuth := f.create(t, "org-a", oauthBody)
	oauthBody["slug"] = "oauthtwo"
	connected := f.create(t, "org-a", oauthBody)
	header := f.create(t, "org-a", mcpBody("plain", live.mcpURL()))
	for id, status := range map[string]string{needsAuth.ID: "auth_required", connected.ID: "ok", header.ID: "auth_required"} {
		_, err := f.pool.Exec(t.Context(), `UPDATE mcp_servers SET status = $2 WHERE id = $1`, id, status)
		require.NoError(t, err)
	}

	items, err := mcprepository.NewMCPRefreshRepo().RefreshCandidates(t.Context(), f.pool)
	require.NoError(t, err)
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ServerID.String())
	}
	require.NotContains(t, ids, needsAuth.ID)
	require.Contains(t, ids, connected.ID)
	require.Contains(t, ids, header.ID)
}
