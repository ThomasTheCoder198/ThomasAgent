package integration

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const oauthCallbackPath = "/api/v1/mcp/oauth/callback"

type oauthFlowFixture struct {
	*mcpFixture
	remote *oauthMCPServer
	server mcpServerView
}

// newOAuthFlowFixture creates an OAuth server in org-a and probes it, so metadata and the dynamic client are stored.
func newOAuthFlowFixture(t *testing.T) *oauthFlowFixture {
	t.Helper()
	remote := newOAuthMCPServer(t, true)
	f := newMCPFixture(t, strings.TrimPrefix(remote.URL, "http://"))
	server := f.oauthServer(t, "org-a", remote)
	require.Equal(t, "MCP_AUTH_REQUIRED", f.probe(t, "org-a", server.ID).ErrorCode)
	return &oauthFlowFixture{mcpFixture: f, remote: remote, server: server}
}

func (f *oauthFlowFixture) start(t *testing.T, org string) (authorizationURL, state string) {
	t.Helper()
	res := f.post(t, org, mcpListPath+"/"+f.server.ID+"/oauth/start", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	authorizationURL = decodeData[map[string]string](t, res)["authorizationUrl"]
	parsed, err := url.Parse(authorizationURL)
	require.NoError(t, err)
	return authorizationURL, parsed.Query().Get("state")
}

// approve opens the authorization URL like the operator's browser does and returns the redirect it answers with.
func (f *oauthFlowFixture) approve(t *testing.T, authorizationURL string) *url.URL {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 5 * time.Second}
	res, err := client.Get(authorizationURL)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusFound, res.StatusCode)
	location, err := res.Location()
	require.NoError(t, err)
	return location
}

func (f *oauthFlowFixture) connect(t *testing.T) (state string) {
	t.Helper()
	authorizationURL, state := f.start(t, "org-a")
	back := f.approve(t, authorizationURL)
	res := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusFound, res.Code, res.Body.String())
	require.Equal(t, "/tools/mcp/"+f.server.ID+"?oauth=ok", res.Header().Get("Location"))
	return state
}

func (f *oauthFlowFixture) stateRows(t *testing.T, state string) int {
	t.Helper()
	return f.countRows(t, `SELECT count(*) FROM mcp_oauth_states WHERE state = $1`, state)
}

func TestMCPOAuthFlow_StartAuthorizeCallbackStoresEncryptedTokens(t *testing.T) {
	f := newOAuthFlowFixture(t)
	authorizationURL, state := f.start(t, "org-a")
	parsed, err := url.Parse(authorizationURL)
	require.NoError(t, err)
	q := parsed.Query()
	require.Equal(t, f.remote.URL+"/authorize", parsed.Scheme+"://"+parsed.Host+parsed.Path)
	require.Equal(t, "code", q.Get("response_type"))
	require.Equal(t, oauthDCRClientID, q.Get("client_id"))
	require.Equal(t, mcpOAuthRedirect, q.Get("redirect_uri"))
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, f.remote.URL+"/mcp", q.Get("resource"))
	require.Equal(t, 1, f.stateRows(t, state))

	var verifierSecret uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT code_verifier_secret_id FROM mcp_oauth_states WHERE state = $1`, state).Scan(&verifierSecret))
	var verifierCipher []byte
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT ciphertext FROM secrets WHERE id = $1`, verifierSecret).Scan(&verifierCipher))
	require.NotEmpty(t, verifierCipher, "the verifier waits in the vault, encrypted")

	back := f.approve(t, authorizationURL)
	require.Equal(t, state, back.Query().Get("state"))
	res := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusFound, res.Code, res.Body.String())
	require.Equal(t, "/tools/mcp/"+f.server.ID+"?oauth=ok", res.Header().Get("Location"))

	f.remote.mu.Lock()
	form := f.remote.lastToken
	f.remote.mu.Unlock()
	require.Equal(t, "authorization_code", form.Get("grant_type"))
	require.Equal(t, mcpOAuthRedirect, form.Get("redirect_uri"))
	require.NotEmpty(t, form.Get("code_verifier"))

	require.Zero(t, f.stateRows(t, state), "the state is single use")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE id = $1`, verifierSecret), "the verifier left the vault")

	var tenantID string
	var accessID uuid.UUID
	var refreshID *uuid.UUID
	var expires *time.Time
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT tenant_id, access_secret_id, refresh_secret_id, expires_at FROM mcp_oauth_tokens WHERE server_id = $1`, f.server.ID).
		Scan(&tenantID, &accessID, &refreshID, &expires))
	require.Equal(t, f.orgs["org-a"], tenantID)
	require.NotNil(t, refreshID)
	require.NotNil(t, expires)
	for _, id := range []uuid.UUID{accessID, *refreshID} {
		var ciphertext []byte
		require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT ciphertext FROM secrets WHERE id = $1`, id).Scan(&ciphertext))
		require.False(t, bytes.Contains(ciphertext, []byte(oauthAccessValue)) || bytes.Contains(ciphertext, []byte(oauthRefreshValue)), "tokens are stored encrypted")
	}

	view := decodeData[mcpServerView](t, f.get(t, "org-a", mcpListPath+"/"+f.server.ID))
	require.Equal(t, "unknown", view.Status, "the next test decides the health")
	require.Contains(t, f.auditActions(t, "org-a"), "mcp.server.oauth.connected")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%marker%'`), "no audit row carries a token")

	ctx := tenant.WithID(t.Context(), f.orgs["org-a"])
	server, err := f.mcp.Get(ctx, uuid.MustParse(f.server.ID))
	require.NoError(t, err)
	headers, err := f.mcp.HeadersFor(ctx, server)
	require.NoError(t, err)
	require.Equal(t, "Bearer "+oauthAccessValue, headers.Get("Authorization"))
}

func TestMCPOAuthFlow_ReplayAndForgedStatesAreRefused(t *testing.T) {
	f := newOAuthFlowFixture(t)
	authorizationURL, _ := f.start(t, "org-a")
	back := f.approve(t, authorizationURL)
	first := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusFound, first.Code)

	replay := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusBadRequest, replay.Code, replay.Body.String())
	require.Contains(t, replay.Body.String(), "MCP_OAUTH_FAILED")

	forged := send(f.router, http.MethodGet, oauthCallbackPath+"?code=x&state=forged", "", f.headers)
	require.Equal(t, http.StatusBadRequest, forged.Code)
	noSession := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", nil)
	require.Equal(t, http.StatusUnauthorized, noSession.Code, "the callback needs the operator's session")
}

func TestMCPOAuthFlow_AnotherUserCannotUseTheState(t *testing.T) {
	f := newOAuthFlowFixture(t)
	authorizationURL, state := f.start(t, "org-a")
	var other uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `INSERT INTO users (tenant_id, email, password_hash, kind) VALUES ('default', 'other@example.com', 'x', 'platform_admin') RETURNING id`).Scan(&other))
	_, err := f.pool.Exec(t.Context(), `UPDATE mcp_oauth_states SET user_id = $2 WHERE state = $1`, state, other)
	require.NoError(t, err)

	back := f.approve(t, authorizationURL)
	res := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	require.Equal(t, 1, f.stateRows(t, state), "the other user's pending authorization is untouched")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_oauth_tokens`))
}

func TestMCPOAuthFlow_ExpiredStateIsRefusedAndConsumed(t *testing.T) {
	f := newOAuthFlowFixture(t)
	authorizationURL, state := f.start(t, "org-a")
	_, err := f.pool.Exec(t.Context(), `UPDATE mcp_oauth_states SET expires_at = now() - interval '1 minute' WHERE state = $1`, state)
	require.NoError(t, err)
	back := f.approve(t, authorizationURL)
	res := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	require.Zero(t, f.stateRows(t, state))
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_oauth_tokens`))
}

func TestMCPOAuthFlow_TokenEndpointFailureRedirectsWithTheCodeOnly(t *testing.T) {
	f := newOAuthFlowFixture(t)
	f.remote.failTokens.Store(true)
	authorizationURL, _ := f.start(t, "org-a")
	back := f.approve(t, authorizationURL)
	res := send(f.router, http.MethodGet, oauthCallbackPath+"?"+back.RawQuery, "", f.headers)
	require.Equal(t, http.StatusFound, res.Code)
	require.Equal(t, "/tools/mcp/"+f.server.ID+"?code=MCP_OAUTH_FAILED&oauth=error", res.Header().Get("Location"))
	require.NotContains(t, res.Body.String()+res.Header().Get("Location"), "leaky-marker")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_oauth_tokens`))

	denied := send(f.router, http.MethodGet, oauthCallbackPath+"?"+url.Values{"error": {"access_denied"}, "state": {"forged"}}.Encode(), "", f.headers)
	require.Equal(t, http.StatusBadRequest, denied.Code, "a forged state with an error param still names no server")
}

func TestMCPOAuthFlow_OrgBCannotStartOrUseOrgAsAuthorization(t *testing.T) {
	f := newOAuthFlowFixture(t)
	res := f.post(t, "org-b", mcpListPath+"/"+f.server.ID+"/oauth/start", nil)
	require.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_oauth_states`), "org-b's attempt left no state")

	f.connect(t)
	var tenantID string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT tenant_id FROM mcp_oauth_tokens WHERE server_id = $1`, f.server.ID).Scan(&tenantID))
	require.Equal(t, f.orgs["org-a"], tenantID, "the tenant came from the state's org, whatever the session's tenant is")
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM mcp_oauth_tokens WHERE tenant_id = $1`, f.orgs["org-b"]))
}

func TestMCPOAuthFlow_StartNeedsDiscoveryAndAClientID(t *testing.T) {
	remote := newOAuthMCPServer(t, false)
	f := newMCPFixture(t, strings.TrimPrefix(remote.URL, "http://"))
	server := f.oauthServer(t, "org-a", remote)
	path := mcpListPath + "/" + server.ID + "/oauth/start"
	require.Equal(t, http.StatusConflict, f.post(t, "org-a", path, nil).Code, "not discovered yet")
	f.probe(t, "org-a", server.ID)
	require.Equal(t, http.StatusConflict, f.post(t, "org-a", path, nil).Code, "no client id: no registration endpoint")
	require.Equal(t, http.StatusOK, f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"oauthClientId": oauthOperatorID}).Code)
	require.Equal(t, http.StatusOK, f.post(t, "org-a", path, nil).Code)
}

func TestMCPOAuthFlow_DeletePurgesTokensClientAndTheirSecrets(t *testing.T) {
	f := newOAuthFlowFixture(t)
	f.connect(t)
	_, pending := f.start(t, "org-a")
	require.Equal(t, 1, f.stateRows(t, pending))
	before := f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"])
	require.Positive(t, before)

	res := f.delete(t, "org-a", mcpListPath+"/"+f.server.ID)
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	for _, table := range []string{"mcp_oauth_tokens", "mcp_oauth_clients", "mcp_oauth_states"} {
		require.Zero(t, f.countRows(t, `SELECT count(*) FROM `+table+` WHERE server_id = $1`, f.server.ID), table)
	}
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]), "no OAuth secret outlives the server")
}

func TestMCPOAuthFlow_ChangingTheURLDropsTheTokenAndClient(t *testing.T) {
	f := newOAuthFlowFixture(t)
	f.connect(t)
	require.Equal(t, 1, f.countRows(t, `SELECT count(*) FROM mcp_oauth_tokens WHERE server_id = $1`, f.server.ID))

	res := f.patch(t, "org-a", mcpListPath+"/"+f.server.ID, map[string]any{"url": f.remote.URL + "/mcp/v2"})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	for _, table := range []string{"mcp_oauth_tokens", "mcp_oauth_clients", "mcp_oauth_states"} {
		require.Zero(t, f.countRows(t, `SELECT count(*) FROM `+table+` WHERE server_id = $1`, f.server.ID), table)
	}
	require.Zero(t, f.countRows(t, `SELECT count(*) FROM secrets WHERE tenant_id = $1`, f.orgs["org-a"]), "no secret of the old connection is left")

	ctx := tenant.WithID(t.Context(), f.orgs["org-a"])
	server, err := f.mcp.Get(ctx, uuid.MustParse(f.server.ID))
	require.NoError(t, err)
	_, err = f.mcp.HeadersFor(ctx, server)
	require.Error(t, err, "the old bearer token is never sent to the new URL")
}
