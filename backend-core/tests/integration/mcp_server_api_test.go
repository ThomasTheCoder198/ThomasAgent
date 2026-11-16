package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	customappcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/controller"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/controller"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	mcpSampleHost  = "sample-mcp:8200"
	mcpSampleURL   = "http://" + mcpSampleHost + "/mcp"
	mcpPublicURL   = "https://mcp.example.com/mcp"
	mcpBodyLimit   = 64 << 10
	mcpListPath    = "/mcp-servers"
	mcpSlugNotes   = "notes"
	mcpHeaderField = "X-Api-Key"

	mcpConnectTimeout = 2 * time.Second
	mcpListTimeout    = 5 * time.Second
	mcpMaxResponse    = 1 << 20
	mcpListPages      = 5

	mcpOAuthRedirect = "https://core.example/api/v1/mcp/oauth/callback"
	mcpOAuthStateTTL = 10 * time.Minute
)

// mcpFixture serves the MCP routes and the Agent tool-source routes behind the real session, CSRF and RequireOrg
// middleware, in the order routes.go uses, with two ready orgs and the platform owner's session.
type mcpFixture struct {
	*customAppFixture
	store *vault.Store
	mcp   mcpservice.MCPServerService
	sync  mcpservice.MCPSyncService
}

// newMCPFixture serves the routes. extraAllow lists host:port pairs of local test servers the registry may reach, on
// top of the sample server of the compose stack.
func newMCPFixture(t *testing.T, extraAllow ...string) *mcpFixture {
	t.Helper()
	auth, _ := newAuthFixture(t)
	orgs := map[string]string{"org-a": uuid.NewString(), "org-b": uuid.NewString()}
	for _, id := range orgs {
		seedReadyOrg(t, auth.pool, id)
	}
	organizations, _, _ := proxyServices(t, newFakeRagx(t), auth.pool, &bytes.Buffer{})
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	store := vault.NewStore(cipher)

	cfg := config.CustomAppConfig{ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout,
		ToolCallsPageLimit: customAppCallsLimit, ToolCallsPageMax: customAppCallsMax}
	appService := customappservice.NewAppService(customapprepository.NewAppRepo(), customapprepository.NewToolRepo(),
		customapprepository.NewAgentSourceRepo(), customapprepository.NewToolCallRepo(),
		repoAgentReader{pool: auth.pool, repo: agentrepository.NewAgentRepo()},
		postgres.NewTransactor(auth.pool), audit.NewWriter(), cfg, func() int { return customAppKBTools }, customAppMaxTools, time.Now)
	allowlist := append([]string{mcpSampleHost}, extraAllow...)
	// The real dialer and guard, so a refresh crosses the same SSRF policy a deployed core applies.
	mcpCfg := config.MCPConfig{ConnectTimeout: mcpConnectTimeout, ToolTimeout: mcpListTimeout, MaxResponseBytes: mcpMaxResponse,
		ListMaxPages: mcpListPages, PrivateAllowlist: allowlist}
	oauthHTTP, err := outbound.NewGuardedClientWith(mcpx.GuardConfig(mcpCfg), &net.Resolver{}, &net.Dialer{Timeout: mcpConnectTimeout})
	require.NoError(t, err)
	flow := mcpservice.OAuthFlow{States: mcprepository.NewOAuthStateRepo(), Tokens: mcprepository.NewOAuthTokenRepo(),
		Exchanger: mcpclient.NewOAuthTokenClient(oauthHTTP, mcpListTimeout, nil), StateTTL: mcpOAuthStateTTL, Now: time.Now}
	oauthService := mcpservice.NewOAuthService(mcprepository.NewMCPServerRepo(), mcprepository.NewOAuthClientRepo(),
		mcpclient.NewOAuthDiscovery(oauthHTTP, mcpMaxResponse, mcpListTimeout, nil), store, postgres.NewTransactor(auth.pool), audit.NewWriter(), mcpOAuthRedirect,
		mcpservice.WithAuthorizationFlow(flow))
	mcpService := mcpservice.NewMCPServerService(mcprepository.NewMCPServerRepo(), customapprepository.NewToolRepo(),
		customapprepository.NewAgentSourceRepo(), store, postgres.NewTransactor(auth.pool), audit.NewWriter(), allowlist, mcpservice.WithOAuthTokens(oauthService))
	toolClient := mcpclient.NewMCPToolClient(mcpx.NewDialer(nil, mcpCfg, nil), mcpService, mcpCfg.ToolTimeout, nil)
	syncService := mcpservice.NewMCPSyncService(mcprepository.NewMCPServerRepo(), customapprepository.NewToolRepo(), toolClient,
		postgres.NewTransactor(auth.pool), audit.NewWriter(), time.Now, mcpservice.WithOAuthDiscovery(oauthService))

	router := httpx.NewRouter(nil)
	api := router.Group("", httpx.LimitRequestDuration(customAppRouteBudget))
	session := api.Group("", authmiddleware.RequireSession(auth, false))
	scoped := session.Group("", orgmiddleware.RequireOrg(organizations))
	scoped.GET("/api/v1/orgs/:orgId/agents/:agentId/source-options", customappcontroller.NewSourceOptionController(customappservice.NewSourceOptionService(auth.pool, customapprepository.NewSourceOptionRepo()), testListLimits).HandleList)
	mountCustomAppsForTest(scoped, customappcontroller.NewAppController(appService, cfg.ManifestMaxBytes, testListLimits, pagination.Limits{Default: cfg.ToolCallsPageLimit, Max: cfg.ToolCallsPageMax}), customappcontroller.NewCollectionController(customappservice.NewCollectionService(auth.pool, customapprepository.NewCollectionRepo(), appService), testListLimits))
	mountMCPServersForTest(scoped, mcpcontroller.NewMCPServerController(mcpService, syncService, mcpBodyLimit, testListLimits, mcpcontroller.WithOAuth(oauthService)))
	oauthController := mcpcontroller.NewOAuthController(oauthService)
	scoped.POST(mcpcontroller.StartPath, oauthController.HandleStart)
	// Like routes.go: the callback sits in the session group with no org, so the tenant comes from the stored state.
	session.GET(mcpcontroller.CallbackPath, oauthController.HandleCallback)

	user, issued, err := auth.Login(platformContext(t.Context()), ownerEmail, ownerPassword)
	require.NoError(t, err)
	base := &customAppFixture{router: router, service: appService, pool: auth.pool, ownerID: user.ID, headers: sessionHeaders(issued.Token, issued.CSRFToken), orgs: orgs}
	return &mcpFixture{customAppFixture: base, store: store, mcp: mcpService, sync: syncService}
}

// mountMCPServersForTest registers the MCP routes exactly as cmd/core/routes.go does (inside RequireOrg there).
func mountMCPServersForTest(routes interface {
	GET(string, ...gin.HandlerFunc) gin.IRoutes
	POST(string, ...gin.HandlerFunc) gin.IRoutes
	PATCH(string, ...gin.HandlerFunc) gin.IRoutes
	DELETE(string, ...gin.HandlerFunc) gin.IRoutes
	PUT(string, ...gin.HandlerFunc) gin.IRoutes
}, c *mcpcontroller.MCPServerController) {
	routes.GET("/api/v1/orgs/:orgId/mcp-servers", c.HandleListServers)
	routes.POST("/api/v1/orgs/:orgId/mcp-servers", c.HandleCreateServer)
	routes.GET("/api/v1/orgs/:orgId/mcp-servers/:serverId", c.HandleGetServer)
	routes.PATCH("/api/v1/orgs/:orgId/mcp-servers/:serverId", c.HandleUpdateServer)
	routes.DELETE("/api/v1/orgs/:orgId/mcp-servers/:serverId", c.HandleDeleteServer)
	routes.PUT("/api/v1/orgs/:orgId/mcp-servers/:serverId/secret", c.HandlePutSecret)
	routes.POST("/api/v1/orgs/:orgId/mcp-servers/:serverId/test", c.HandleTestServer)
	routes.POST("/api/v1/orgs/:orgId/mcp-servers/:serverId/refresh", c.HandleRefreshServer)
}

type mcpServerView struct {
	ID            string  `json:"id"`
	SourceID      string  `json:"sourceId"`
	Slug          string  `json:"slug"`
	Name          string  `json:"name"`
	URL           string  `json:"url"`
	Transport     string  `json:"transport"`
	AuthKind      string  `json:"authKind"`
	HeaderName    string  `json:"headerName"`
	HasSecret     bool    `json:"hasSecret"`
	Status        string  `json:"status"`
	LastErrorCode string  `json:"lastErrorCode"`
	LastCheckedAt *string `json:"lastCheckedAt"`
	ToolCount     int     `json:"toolCount"`
	Tools         []any   `json:"tools"`
}

func mcpBody(slug, url string) map[string]any {
	return map[string]any{"slug": slug, "name": "Notes server", "url": url, "transport": "streamable_http", "authKind": "none"}
}

func (f *mcpFixture) create(t *testing.T, org string, body map[string]any) mcpServerView {
	t.Helper()
	res := f.post(t, org, mcpListPath, body)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	return decodeData[mcpServerView](t, res)
}

// orgContext is the tenant context repositories need when a test talks to them directly.
func (f *mcpFixture) orgContext(t *testing.T, org string) context.Context {
	t.Helper()
	return tenant.WithID(t.Context(), f.orgs[org])
}

// attachSecret stores a vault secret for the server and points the row at it, as the header-secret task will.
func (f *mcpFixture) attachSecret(t *testing.T, org, serverID string) uuid.UUID {
	t.Helper()
	ctx := f.orgContext(t, org)
	var secretID uuid.UUID
	require.NoError(t, postgres.WithTransaction(ctx, f.pool, func(tx pgx.Tx) error {
		var err error
		secretID, err = f.store.Put(ctx, tx, "super-secret-value")
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE mcp_servers SET secret_id = $2 WHERE id = $1`, serverID, secretID)
		return err
	}))
	return secretID
}

func (f *mcpFixture) auditActions(t *testing.T, org string) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT action FROM audit_events WHERE tenant_id = $1 AND action LIKE 'mcp.server.%' ORDER BY created_at`, f.orgs[org])
	require.NoError(t, err)
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action string
		require.NoError(t, rows.Scan(&action))
		actions = append(actions, action)
	}
	return actions
}

func TestMCPServerAPI_CreateListGetPatchDelete(t *testing.T) {
	f := newMCPFixture(t)
	created := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	require.Equal(t, "unknown", created.Status)
	require.False(t, created.HasSecret)
	require.Equal(t, 0, created.ToolCount)
	require.Empty(t, created.LastErrorCode)
	require.Nil(t, created.LastCheckedAt)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE id = $1 AND kind = 'mcp' AND app_id IS NULL AND tenant_id = $2`, created.SourceID, f.orgs["org-a"]))

	list := decodeData[[]mcpServerView](t, f.get(t, "org-a", mcpListPath))
	require.Len(t, list, 1)
	require.Equal(t, created.ID, list[0].ID)

	one := decodeData[mcpServerView](t, f.get(t, "org-a", mcpListPath+"/"+created.ID))
	require.Equal(t, mcpPublicURL, one.URL)
	require.Nil(t, one.Tools, "tools have their own paged subresource")

	// A rename keeps the status; a URL change resets it. Seed "ok" so the reset is visible.
	_, err := f.pool.Exec(t.Context(), `UPDATE mcp_servers SET status = 'ok', last_checked_at = now() WHERE id = $1`, created.ID)
	require.NoError(t, err)
	renamed := decodeData[mcpServerView](t, f.patch(t, "org-a", mcpListPath+"/"+created.ID, map[string]any{"name": "Renamed"}))
	require.Equal(t, "Renamed", renamed.Name)
	require.Equal(t, "ok", renamed.Status)

	moved := decodeData[mcpServerView](t, f.patch(t, "org-a", mcpListPath+"/"+created.ID, map[string]any{"url": mcpSampleURL}))
	require.Equal(t, mcpSampleURL, moved.URL)
	require.Equal(t, "unknown", moved.Status)

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+created.ID).Code)
	require.Empty(t, decodeData[[]mcpServerView](t, f.get(t, "org-a", mcpListPath)))
	requireErrorCode(t, f.get(t, "org-a", mcpListPath+"/"+created.ID), "MCP_SERVER_NOT_FOUND")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM mcp_servers WHERE id = $1 AND deleted_at IS NOT NULL`, created.ID), "soft delete keeps the row")
	require.Equal(t, []string{"mcp.server.created", "mcp.server.updated", "mcp.server.updated", "mcp.server.deleted"}, f.auditActions(t, "org-a"))
}

func TestMCPServerAPI_SlugTakenAndReusedAfterDelete(t *testing.T) {
	f := newMCPFixture(t)
	first := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	sourcesBefore := f.countRows(t, `SELECT count(*) FROM tool_sources WHERE tenant_id = $1`, f.orgs["org-a"])

	res := f.post(t, "org-a", mcpListPath, mcpBody(mcpSlugNotes, mcpPublicURL))
	require.Equal(t, http.StatusConflict, res.Code)
	requireErrorCode(t, res, "MCP_SERVER_SLUG_TAKEN")
	require.Equal(t, sourcesBefore, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE tenant_id = $1`, f.orgs["org-a"]), "the refused create leaves no tool_sources row")

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+first.ID).Code)
	second := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	require.NotEqual(t, first.ID, second.ID)
	require.NotEqual(t, first.SourceID, second.SourceID)
}

func TestMCPServerAPI_ValidationAndDestinationPolicy(t *testing.T) {
	f := newMCPFixture(t)
	for name, mutate := range map[string]func(map[string]any){
		"bad slug":           func(b map[string]any) { b["slug"] = "Bad_Slug" },
		"empty name":         func(b map[string]any) { b["name"] = "  " },
		"relative url":       func(b map[string]any) { b["url"] = "/mcp" },
		"bad transport":      func(b map[string]any) { b["transport"] = "ws" },
		"header needs name":  func(b map[string]any) { b["authKind"] = "header" },
		"denied header name": func(b map[string]any) { b["authKind"], b["headerName"] = "header", "Cookie" },
		"name on none auth":  func(b map[string]any) { b["headerName"] = mcpHeaderField },
	} {
		body := mcpBody("v"+uuid.NewString()[:8], mcpPublicURL)
		mutate(body)
		res := f.post(t, "org-a", mcpListPath, body)
		require.Equal(t, http.StatusBadRequest, res.Code, name+": "+res.Body.String())
		requireErrorCode(t, res, "VALIDATION_FAILED")
	}
	for _, raw := range []string{"http://mcp.example.com/mcp", "https://169.254.169.254/latest", "https://127.0.0.1/mcp", "http://sample-mcp:9999/mcp"} {
		res := f.post(t, "org-a", mcpListPath, mcpBody("d"+uuid.NewString()[:8], raw))
		require.Equal(t, http.StatusBadRequest, res.Code, raw)
		requireErrorCode(t, res, "MCP_DESTINATION_REJECTED")
	}
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_servers`), "no refused request stored anything")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM tool_sources WHERE kind = 'mcp'`))

	body := mcpBody("sample", mcpSampleURL)
	body["authKind"], body["headerName"] = "header", mcpHeaderField
	server := f.create(t, "org-a", body)
	require.Equal(t, mcpHeaderField, server.HeaderName, "an allowlisted host:port may use http")

	// Leaving the header kind drops the name; the table check would otherwise turn a loose patch into a 500.
	none := decodeData[mcpServerView](t, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"authKind": "none"}))
	require.Empty(t, none.HeaderName)
	require.Equal(t, http.StatusBadRequest, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"authKind": "header"}).Code)
	require.Equal(t, http.StatusBadRequest, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{}).Code, "an empty patch is refused")
	requireErrorCode(t, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"url": "http://evil.example.com/mcp"}), "MCP_DESTINATION_REJECTED")
}

func TestMCPServerAPI_TenantIsolation(t *testing.T) {
	f := newMCPFixture(t)
	a := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	b := f.create(t, "org-b", mcpBody(mcpSlugNotes, mcpPublicURL)) // the same slug in another org is fine
	require.NotEqual(t, a.ID, b.ID)

	require.Equal(t, []string{a.ID}, ids(decodeData[[]mcpServerView](t, f.get(t, "org-a", mcpListPath))))
	require.Equal(t, []string{b.ID}, ids(decodeData[[]mcpServerView](t, f.get(t, "org-b", mcpListPath))))

	path := mcpListPath + "/" + b.ID
	for name, res := range map[string]*httptest.ResponseRecorder{
		"get":    f.get(t, "org-a", path),
		"patch":  f.patch(t, "org-a", path, map[string]any{"name": "hijacked"}),
		"delete": f.delete(t, "org-a", path),
	} {
		require.Equal(t, http.StatusNotFound, res.Code, name)
		requireErrorCode(t, res, "MCP_SERVER_NOT_FOUND")
	}
	untouched := decodeData[mcpServerView](t, f.get(t, "org-b", path))
	require.Equal(t, "Notes server", untouched.Name, "A's refused PATCH changed nothing of B's")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM mcp_servers WHERE id = $1 AND deleted_at IS NULL`, b.ID))

	// The platform tenant has no org routes: RequireOrg refuses it before the controller runs.
	require.Equal(t, http.StatusNotFound, f.get(t, "default", mcpListPath).Code)
	require.Equal(t, http.StatusNotFound, f.post(t, "default", mcpListPath, mcpBody("platform", mcpPublicURL)).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_servers WHERE tenant_id = 'default'`))
	_, err := f.pool.Exec(t.Context(), `INSERT INTO mcp_servers (tenant_id, source_id, slug, name, url, transport, auth_kind) VALUES ('default', gen_random_uuid(), 'x1', 'n', 'https://a.example.com', 'sse', 'none')`)
	require.Error(t, err, "the table itself refuses the platform tenant")
}

func ids(servers []mcpServerView) []string {
	out := make([]string, 0, len(servers))
	for _, s := range servers {
		out = append(out, s.ID)
	}
	return out
}

func TestMCPServerAPI_SecretIsClearedOnlyOnRequest(t *testing.T) {
	f := newMCPFixture(t)
	body := mcpBody(mcpSlugNotes, mcpPublicURL)
	body["authKind"], body["headerName"] = "header", mcpHeaderField
	server := f.create(t, "org-a", body)
	secretID := f.attachSecret(t, "org-a", server.ID)

	res := f.get(t, "org-a", mcpListPath+"/"+server.ID)
	require.True(t, decodeData[mcpServerView](t, res).HasSecret)
	require.NotContains(t, res.Body.String(), "super-secret-value")
	require.NotContains(t, res.Body.String(), secretID.String(), "the secret id is not part of the DTO either")

	moved := decodeData[mcpServerView](t, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"url": mcpSampleURL}))
	require.True(t, moved.HasSecret, "a new URL keeps the secret unless clearSecret is sent")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM secrets WHERE id = $1`, secretID))

	cleared := decodeData[mcpServerView](t, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"clearSecret": true}))
	require.False(t, cleared.HasSecret)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE id = $1`, secretID))

	again := f.attachSecret(t, "org-a", server.ID)
	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+server.ID).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE id = $1`, again), "a deleted server leaves no secret behind")
}

func TestMCPServerAPI_DeleteRemovesTheSourceFromAgentsAndBlocksReEnabling(t *testing.T) {
	f := newMCPFixture(t)
	server := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	agent, other := f.seedAgent(t, "org-a"), f.seedAgent(t, "org-a")
	for _, id := range []string{agent, other} {
		res := f.put(t, "org-a", sourcesPath(id), map[string]any{"sourceIds": []string{server.SourceID}})
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	}
	require.Equal(t, 2, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE source_id = $1`, server.SourceID))

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+server.ID).Code)
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE source_id = $1`, server.SourceID), "the source leaves every Agent in the same transaction")
	require.Empty(t, decodeData[agentToolSources](t, f.get(t, "org-a", sourcesPath(agent))).SourceIDs)

	res := f.put(t, "org-a", sourcesPath(agent), map[string]any{"sourceIds": []string{server.SourceID}})
	require.Equal(t, http.StatusNotFound, res.Code, "a deleted server's source cannot be enabled again: "+res.Body.String())
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM agent_tool_sources WHERE source_id = $1`, server.SourceID))
}

// TestMCPServerAPI_DeletedServerToolsAreHidden covers liveSourceClause: until the sync task exists the tool row is
// seeded straight through the tool repository, like a sync would write it.
func TestMCPServerAPI_DeletedServerToolsAreHidden(t *testing.T) {
	f := newMCPFixture(t)
	server := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	repo := customapprepository.NewToolRepo()
	ctx := f.orgContext(t, "org-a")
	sourceID := uuid.MustParse(server.SourceID)
	var tool appmodel.Tool
	require.NoError(t, postgres.WithTransaction(ctx, f.pool, func(tx pgx.Tx) error {
		var err error
		tool, err = repo.Upsert(ctx, tx, appmodel.Tool{ID: uuid.New(), SourceID: sourceID, Name: "search", Policy: appmodel.PolicyAsk, Fingerprint: "fp"})
		return err
	}))
	require.Equal(t, 1, decodeData[mcpServerView](t, f.get(t, "org-a", mcpListPath+"/"+server.ID)).ToolCount)

	listed, err := repo.ListBySource(ctx, f.pool, sourceID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	got, err := repo.Get(ctx, f.pool, tool.ID)
	require.NoError(t, err)
	require.Equal(t, "search", got.Name)

	require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", mcpListPath+"/"+server.ID).Code)

	listed, err = repo.ListBySource(ctx, f.pool, sourceID)
	require.NoError(t, err)
	require.Empty(t, listed, "listings hide a deleted server's tools")
	_, err = repo.Get(ctx, f.pool, tool.ID)
	require.Error(t, err)
	tool.Policy = appmodel.PolicyOff
	require.Error(t, repo.Update(ctx, f.pool, tool), "writes are refused too")
	_, changed, err := repo.SetPolicyAlwaysAllow(ctx, f.pool, tool.ID)
	require.NoError(t, err)
	require.False(t, changed, "an approval's always-allow cannot revive a deleted server's tool")
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM tools WHERE id = $1 AND policy = 'ask'`, tool.ID), "the row itself is untouched")
}

// TestMCPServerAPI_SourceStatesWaitForAnInFlightDelete: a PUT tool-sources racing a server delete must not read the
// source as live and then re-insert it after the delete removed it from the Agents (the same lock the App path takes).
func TestMCPServerAPI_SourceStatesWaitForAnInFlightDelete(t *testing.T) {
	f := newMCPFixture(t)
	server := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	ctx := f.orgContext(t, "org-a")
	servers, sources := mcprepository.NewMCPServerRepo(), customapprepository.NewAgentSourceRepo()

	deleting, err := f.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = deleting.Rollback(ctx) }()
	_, err = servers.GetForUpdate(ctx, deleting, uuid.MustParse(server.ID))
	require.NoError(t, err)
	require.NoError(t, servers.SoftDelete(ctx, deleting, uuid.MustParse(server.ID)))

	type result struct {
		states []appmodel.SourceState
		err    error
	}
	done := make(chan result, 1)
	go func() {
		var res result
		res.err = postgres.WithTransaction(ctx, f.pool, func(tx pgx.Tx) error {
			var err error
			res.states, err = sources.SourceStates(ctx, tx, []uuid.UUID{uuid.MustParse(server.SourceID)})
			return err
		})
		done <- res
	}()

	select {
	case res := <-done:
		t.Fatalf("SourceStates returned before the delete committed: %+v", res)
	case <-time.After(time.Second):
	}
	require.NoError(t, deleting.Commit(ctx))
	res := <-done
	require.NoError(t, res.err)
	require.Len(t, res.states, 1)
	require.False(t, res.states[0].Live, "once the delete committed the source is not live")
}
