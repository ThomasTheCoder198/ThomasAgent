package integration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/controller"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const mcpAPIOrigin = "http://localhost:8086"

type mcpKeyFixture struct {
	router  *gin.Engine
	pool    *pgxpool.Pool
	service mcpservice.MCPKeyService
	agentA  uuid.UUID
	agentB  uuid.UUID
}

func newMCPKeyFixture(t *testing.T, maxKeys int) *mcpKeyFixture {
	t.Helper()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	f := &mcpKeyFixture{pool: pool, agentA: seedAgent(t, pool, "org-a", "A"), agentB: seedAgent(t, pool, "org-b", "B")}
	cfg := config.MCPServerConfig{Enabled: true, PublicOrigin: mcpAPIOrigin, KeyNameMaxRunes: 80, MaxKeysPerAgent: maxKeys}
	f.service = mcpservice.NewMCPKeyService(mcpservice.MCPKeyServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), Keys: mcprepository.NewKeyRepo(),
		Agents: widgetAgentReader{pool: pool, repo: agentrepository.NewAgentRepo()}, Audit: audit.NewWriter(),
		Cfg: cfg, Random: rand.Reader, Now: time.Now,
	})
	router := httpx.NewRouter(nil)
	router.Use(func(ctx *gin.Context) { // stands in for RequireOrg
		ctx.Request = ctx.Request.WithContext(tenant.WithID(ctx.Request.Context(), ctx.Param("orgId")))
		ctx.Next()
	})
	c := mcpcontroller.NewMCPKeyController(f.service, mcpcontroller.KeyControllerParams{MaxBodyBytes: testMaxBodyBytes,
		Limits: pagination.Limits{Default: 2, Max: 100}, PublicOrigin: mcpAPIOrigin, Enabled: true})
	base := "/api/v1/orgs/:orgId/agents/:agentId/mcp-keys"
	router.GET(base, c.HandleListKeys)
	router.POST(base, c.HandleCreateKey)
	router.PATCH(base+"/:keyId", c.HandleUpdateKey)
	router.POST(base+"/:keyId/revoke", c.HandleRevokeKey)
	f.router = router
	return f
}

func mcpPath(org string, agent uuid.UUID, suffix string) string {
	return "/api/v1/orgs/" + org + "/agents/" + agent.String() + "/mcp-keys" + suffix
}

func (f *mcpKeyFixture) create(t *testing.T, org string, agent uuid.UUID, body string) map[string]any {
	t.Helper()
	res := send(f.router, http.MethodPost, mcpPath(org, agent, ""), body, nil)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	return dataOf(t, res)
}

func TestMCPKeyAPI_CreateListUpdateRevoke(t *testing.T) {
	f := newMCPKeyFixture(t, 10)
	ctx := context.Background()

	created := f.create(t, "org-a", f.agentA, `{"name":" Claude Code ","ratePerMinute":30,"dailyCapUsd":5}`)
	secret := created["secret"].(string)
	key := created["key"].(map[string]any)
	require.Regexp(t, `^mcp_[0-9A-Za-z]{32}$`, secret)
	require.Equal(t, mcpAPIOrigin+"/mcp/v1/agents/"+f.agentA.String(), created["endpointUrl"])
	require.Equal(t, secret[:8], key["keyPrefix"])
	require.Equal(t, "Claude Code", key["name"])
	require.Equal(t, "active", key["status"])
	keyID := uuid.MustParse(key["id"].(string))

	// The table keeps the hash and never the secret.
	var stored int
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT count(*) FROM agent_mcp_keys WHERE key_hash = $1 AND key_prefix = $2`,
		mcpmodel.HashSecret(secret), secret[:8]).Scan(&stored))
	require.Equal(t, 1, stored)
	found, err := mcprepository.NewKeyRepo().GetByHash(ctx, f.pool, mcpmodel.HashSecret(secret))
	require.NoError(t, err)
	require.Equal(t, keyID, found.ID)
	require.Equal(t, "org-a", found.TenantID)
	require.Equal(t, f.agentA, found.AgentID)
	_, err = mcprepository.NewKeyRepo().GetByHash(ctx, f.pool, mcpmodel.HashSecret(secret+"x"))
	require.ErrorIs(t, err, errors.ErrMCPKeyNotFound)

	res := send(f.router, http.MethodPost, mcpPath("org-a", f.agentA, ""), `{"name":"Claude Code"}`, nil)
	require.Equal(t, http.StatusConflict, res.Code)
	require.Equal(t, "MCP_KEY_NAME_CONFLICT", errorOf(t, res)["code"])
	other := f.create(t, "org-a", f.agentA, `{"name":"Partner","expiresAt":"2999-01-01T00:00:00Z"}`)
	third := f.create(t, "org-a", f.agentA, `{"name":"Third"}`)

	// Today's calls are distinct runs and today's spend is the ledger sum; yesterday and other keys do not count.
	runA, runB := uuid.New(), uuid.New()
	insertUsage := func(run uuid.UUID, k uuid.UUID, cost float64, at time.Time) {
		_, err := f.pool.Exec(ctx, `INSERT INTO llm_usage (call_key, tenant_id, run_id, provider, model_ref, role, cost_usd, cost_source, outcome, mcp_key_id, created_at)
			VALUES ($1, 'org-a', $2, 'p', 'm', 'chat.default', $3, 'provider', 'success', $4, $5)`, uuid.NewString(), run, cost, k, at)
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	insertUsage(runA, keyID, 0.25, now)
	insertUsage(runA, keyID, 0.25, now)
	insertUsage(runB, keyID, 0.5, now)
	insertUsage(uuid.New(), keyID, 9, time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Add(-time.Second))
	insertUsage(uuid.New(), uuid.MustParse(other["key"].(map[string]any)["id"].(string)), 7, now)

	res = send(f.router, http.MethodGet, mcpPath("org-a", f.agentA, "?limit=2"), "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var page struct {
		Data struct {
			Items         []map[string]any `json:"items"`
			EndpointURL   string           `json:"endpointUrl"`
			ServerEnabled bool             `json:"serverEnabled"`
		} `json:"data"`
		Meta struct {
			Page struct {
				Cursor *string `json:"cursor"`
			} `json:"page"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &page))
	require.Equal(t, []any{third["key"].(map[string]any)["name"], other["key"].(map[string]any)["name"]},
		[]any{page.Data.Items[0]["name"], page.Data.Items[1]["name"]}, "newest first")
	require.True(t, page.Data.ServerEnabled)
	require.NotNil(t, page.Meta.Page.Cursor)
	res = send(f.router, http.MethodGet, mcpPath("org-a", f.agentA, "?limit=2&cursor="+*page.Meta.Page.Cursor), "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var last struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &last))
	require.Len(t, last.Data.Items, 1)
	require.EqualValues(t, 2, last.Data.Items[0]["callsToday"])
	require.EqualValues(t, 1, last.Data.Items[0]["spendTodayUsd"])
	require.NotContains(t, res.Body.String(), secret)

	// Patch: null clears, absent keeps, the secret never changes.
	res = send(f.router, http.MethodPatch, mcpPath("org-a", f.agentA, "/"+keyID.String()), `{"name":"Renamed","ratePerMinute":null}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	patched := dataOf(t, res)
	require.Equal(t, "Renamed", patched["name"])
	require.Nil(t, patched["ratePerMinute"])
	require.EqualValues(t, 5, patched["dailyCapUsd"])
	res = send(f.router, http.MethodPatch, mcpPath("org-a", f.agentA, "/"+keyID.String()), `{"name":"Partner"}`, nil)
	require.Equal(t, http.StatusConflict, res.Code, "a rename onto another key's name")
	res = send(f.router, http.MethodPatch, mcpPath("org-a", f.agentA, "/"+keyID.String()), `{"expiresAt":"2000-01-01T00:00:00Z"}`, nil)
	require.Equal(t, http.StatusBadRequest, res.Code)

	// Revoke twice keeps the first revocation time.
	res = send(f.router, http.MethodPost, mcpPath("org-a", f.agentA, "/"+keyID.String()+"/revoke"), "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	first := dataOf(t, res)
	require.Equal(t, "revoked", first["status"])
	time.Sleep(20 * time.Millisecond)
	res = send(f.router, http.MethodPost, mcpPath("org-a", f.agentA, "/"+keyID.String()+"/revoke"), "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	var revokedAt []time.Time
	rows, err := f.pool.Query(ctx, `SELECT revoked_at FROM agent_mcp_keys WHERE id = $1`, keyID)
	require.NoError(t, err)
	for rows.Next() {
		var at time.Time
		require.NoError(t, rows.Scan(&at))
		revokedAt = append(revokedAt, at)
	}
	rows.Close()
	require.Len(t, revokedAt, 1)

	// Audit rows name fields, never the secret, hash or name.
	var actions, metadata []string
	rows, err = f.pool.Query(ctx, `SELECT action, metadata::text FROM audit_events WHERE tenant_id = 'org-a' AND action LIKE 'mcp_key.%' ORDER BY created_at, id`)
	require.NoError(t, err)
	for rows.Next() {
		var action, meta string
		require.NoError(t, rows.Scan(&action, &meta))
		actions, metadata = append(actions, action), append(metadata, meta)
	}
	rows.Close()
	require.Equal(t, []string{"mcp_key.created", "mcp_key.created", "mcp_key.created", "mcp_key.updated", "mcp_key.revoked"}, actions)
	for _, meta := range metadata {
		require.NotContains(t, meta, secret)
		require.NotContains(t, meta, "Claude")
	}
}

func TestMCPKeyAPI_TenantIsolationAndAgentScope(t *testing.T) {
	f := newMCPKeyFixture(t, 10)
	created := f.create(t, "org-a", f.agentA, `{"name":"a"}`)
	keyID := created["key"].(map[string]any)["id"].(string)

	// org-b cannot see, change or revoke org-a's key, nor create under org-a's Agent.
	for _, call := range []struct{ method, path, body string }{
		{http.MethodPatch, mcpPath("org-b", f.agentA, "/"+keyID), `{"name":"x"}`},
		{http.MethodPost, mcpPath("org-b", f.agentA, "/"+keyID+"/revoke"), ""},
		{http.MethodPatch, mcpPath("org-b", f.agentB, "/"+keyID), `{"name":"x"}`},
	} {
		res := send(f.router, call.method, call.path, call.body, nil)
		require.Equal(t, http.StatusNotFound, res.Code, call.path)
		require.Equal(t, "MCP_KEY_NOT_FOUND", errorOf(t, res)["code"])
	}
	// A key is reachable only through its own Agent.
	res := send(f.router, http.MethodPost, mcpPath("org-a", f.agentB, "/"+keyID+"/revoke"), "", nil)
	require.Equal(t, http.StatusNotFound, res.Code)
	for _, call := range []struct{ method, body string }{{http.MethodGet, ""}, {http.MethodPost, `{"name":"x"}`}} {
		res = send(f.router, call.method, mcpPath("org-b", f.agentA, ""), call.body, nil)
		require.Equal(t, http.StatusNotFound, res.Code)
		require.Equal(t, "AGENT_NOT_FOUND", errorOf(t, res)["code"])
	}
	res = send(f.router, http.MethodGet, mcpPath("org-b", f.agentB, ""), "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	require.NotContains(t, res.Body.String(), keyID)
}

func TestMCPKeyAPI_LimitCountsOnlyUnrevokedKeys(t *testing.T) {
	f := newMCPKeyFixture(t, 2)
	first := f.create(t, "org-a", f.agentA, `{"name":"one"}`)
	f.create(t, "org-a", f.agentA, `{"name":"two"}`)
	res := send(f.router, http.MethodPost, mcpPath("org-a", f.agentA, ""), `{"name":"three"}`, nil)
	require.Equal(t, http.StatusConflict, res.Code)
	require.Equal(t, "MCP_KEY_LIMIT_REACHED", errorOf(t, res)["code"])
	f.create(t, "org-b", f.agentB, `{"name":"one"}`) // another Agent has its own count

	// Revoking frees a slot.
	res = send(f.router, http.MethodPost, mcpPath("org-a", f.agentA, "/"+first["key"].(map[string]any)["id"].(string)+"/revoke"), "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	f.create(t, "org-a", f.agentA, `{"name":"three"}`)
}

func TestMCPKeyRepo_TouchLastUsedHonoursResolution(t *testing.T) {
	f := newMCPKeyFixture(t, 10)
	ctx := context.Background()
	created := f.create(t, "org-a", f.agentA, `{"name":"a"}`)
	keyID := uuid.MustParse(created["key"].(map[string]any)["id"].(string))
	repo := mcprepository.NewKeyRepo()
	read := func() *time.Time {
		var at *time.Time
		require.NoError(t, f.pool.QueryRow(ctx, `SELECT last_used_at FROM agent_mcp_keys WHERE id = $1`, keyID).Scan(&at))
		return at
	}
	require.Nil(t, read())
	require.NoError(t, repo.TouchLastUsed(ctx, f.pool, keyID, time.Now().Add(-time.Minute)))
	firstAt := read()
	require.NotNil(t, firstAt)
	time.Sleep(20 * time.Millisecond)
	require.NoError(t, repo.TouchLastUsed(ctx, f.pool, keyID, time.Now().Add(-time.Minute)))
	require.True(t, firstAt.Equal(*read()), "touched within the resolution: unchanged")
	require.NoError(t, repo.TouchLastUsed(ctx, f.pool, keyID, time.Now().Add(time.Minute)))
	require.True(t, read().After(*firstAt), "older than the resolution: refreshed")
}
