package integration

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	oauthDCRClientID   = "dcr-client-1"
	oauthOperatorID    = "operator-client"
	oauthOperatorValue = "operator-secret-marker-5521"
	oauthAccessValue   = "access-token-marker-7001"
	oauthRefreshValue  = "refresh-token-marker-7002"
)

// oauthMCPServer is one origin that plays the MCP server and its authorization server: it answers 401 with a
// resource_metadata challenge, publishes both metadata documents and optionally accepts dynamic registration.
type oauthMCPServer struct {
	*httptest.Server
	registrations atomic.Int32
	// The authorization side (3b.4-2): the codes it issued and what its token endpoint last received.
	mu         sync.Mutex
	codes      map[string]string // code -> PKCE challenge
	lastToken  url.Values
	failTokens atomic.Bool
}

func newOAuthMCPServer(t *testing.T, withDCR bool) *oauthMCPServer {
	t.Helper()
	s := &oauthMCPServer{codes: map[string]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/authorize", s.authorize)
	mux.HandleFunc("/token", s.token)
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.URL+`/.well-known/oauth-protected-resource/mcp"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"resource": s.URL + "/mcp", "authorization_servers": []string{s.URL}})
	})
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		meta := map[string]any{"issuer": s.URL, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token",
			"code_challenge_methods_supported": []string{"S256"}}
		if withDCR {
			meta["registration_endpoint"] = s.URL + "/register"
		}
		_ = json.NewEncoder(w).Encode(meta)
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, _ *http.Request) {
		s.registrations.Add(1)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"client_id":"` + oauthDCRClientID + `"}`))
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// authorize auto-approves like the sample server: it checks the request the way a real server must (PKCE S256, the
// RFC 8707 resource, the redirect URI) and answers with a redirect carrying the code and the state.
func (s *oauthMCPServer) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("response_type") != "code" || q.Get("client_id") != oauthDCRClientID && q.Get("client_id") != oauthOperatorID ||
		q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("resource") != s.URL+"/mcp" || q.Get("redirect_uri") == "" {
		http.Error(w, "invalid_request", http.StatusBadRequest)
		return
	}
	code := "code-" + uuid.NewString()
	s.mu.Lock()
	s.codes[code] = q.Get("code_challenge")
	s.mu.Unlock()
	http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
}

func (s *oauthMCPServer) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	s.mu.Lock()
	s.lastToken = r.PostForm
	challenge := s.codes[r.PostForm.Get("code")]
	delete(s.codes, r.PostForm.Get("code"))
	s.mu.Unlock()
	digest := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	w.Header().Set("Content-Type", "application/json")
	if s.failTokens.Load() || challenge == "" || base64.RawURLEncoding.EncodeToString(digest[:]) != challenge || r.PostForm.Get("resource") != s.URL+"/mcp" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"leaky-marker"}`))
		return
	}
	_, _ = w.Write([]byte(`{"access_token":"` + oauthAccessValue + `","token_type":"Bearer","expires_in":3600,"refresh_token":"` + oauthRefreshValue + `","scope":"notes"}`))
}

func (f *mcpFixture) oauthServer(t *testing.T, org string, server *oauthMCPServer) mcpServerView {
	t.Helper()
	body := mcpBody(mcpSlugNotes, server.URL+"/mcp")
	body["authKind"] = "oauth"
	return f.create(t, org, body)
}

type oauthClientRow struct {
	Tenant, Issuer, Authorization, Token, Registration, ClientID, Resource string
	SecretID                                                               *string
}

func (f *mcpFixture) oauthRow(t *testing.T, serverID string) (oauthClientRow, bool) {
	t.Helper()
	var row oauthClientRow
	var registration, clientID *string
	err := f.pool.QueryRow(t.Context(), `SELECT tenant_id, issuer, authorization_endpoint, token_endpoint, registration_endpoint, client_id, client_secret_id::text, resource
		FROM mcp_oauth_clients WHERE server_id = $1`, serverID).
		Scan(&row.Tenant, &row.Issuer, &row.Authorization, &row.Token, &registration, &clientID, &row.SecretID, &row.Resource)
	if err != nil {
		return oauthClientRow{}, false
	}
	if registration != nil {
		row.Registration = *registration
	}
	if clientID != nil {
		row.ClientID = *clientID
	}
	return row, true
}

func TestMCPOAuth_TestDiscoversTheAuthorizationServerAndRegistersOnce(t *testing.T) {
	remote := newOAuthMCPServer(t, true)
	f := newMCPFixture(t, strings.TrimPrefix(remote.URL, "http://"))
	server := f.oauthServer(t, "org-a", remote)

	result := f.probe(t, "org-a", server.ID)
	require.False(t, result.OK)
	require.Equal(t, "MCP_AUTH_REQUIRED", result.ErrorCode)

	row, found := f.oauthRow(t, server.ID)
	require.True(t, found, "discovery stored the metadata")
	require.Equal(t, f.orgs["org-a"], row.Tenant, "the row lives under the org's tenant")
	require.Equal(t, remote.URL, row.Issuer)
	require.Equal(t, remote.URL+"/authorize", row.Authorization)
	require.Equal(t, remote.URL+"/token", row.Token)
	require.Equal(t, remote.URL+"/register", row.Registration)
	require.Equal(t, remote.URL+"/mcp", row.Resource)
	require.Equal(t, oauthDCRClientID, row.ClientID, "dynamic registration filled the client id")
	require.Nil(t, row.SecretID, "a public client has no secret")

	f.probe(t, "org-a", server.ID)
	require.EqualValues(t, 1, remote.registrations.Load(), "a repeated probe never registers again")

	view := decodeData[mcpServerView](t, f.get(t, "org-a", mcpListPath+"/"+server.ID))
	require.Equal(t, "auth_required", view.Status)
	require.Equal(t, "MCP_AUTH_REQUIRED", view.LastErrorCode)
	require.Contains(t, f.auditActions(t, "org-a"), "mcp.server.oauth.registered")

	res := f.post(t, "org-a", mcpListPath+"/"+server.ID+"/refresh", nil)
	require.Equal(t, http.StatusConflict, res.Code, "a refresh of an unconnected OAuth server says authorization is required")
	require.Contains(t, res.Body.String(), "MCP_AUTH_REQUIRED")
}

func TestMCPOAuth_WithoutRegistrationTheOperatorEntersAClientAndSecret(t *testing.T) {
	remote := newOAuthMCPServer(t, false)
	f := newMCPFixture(t, strings.TrimPrefix(remote.URL, "http://"))
	server := f.oauthServer(t, "org-a", remote)
	path := mcpListPath + "/" + server.ID

	res := f.patch(t, "org-a", path, map[string]any{"oauthClientId": oauthOperatorID})
	require.Equal(t, http.StatusConflict, res.Code, "nothing is discovered yet: "+res.Body.String())

	f.probe(t, "org-a", server.ID)
	row, _ := f.oauthRow(t, server.ID)
	require.Empty(t, row.ClientID, "no registration endpoint: the client id stays empty")
	require.Empty(t, row.Registration)
	require.Zero(t, remote.registrations.Load())

	res = f.patch(t, "org-a", path, map[string]any{"oauthClientId": oauthOperatorID, "oauthClientSecret": oauthOperatorValue})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.NotContains(t, res.Body.String(), oauthOperatorValue)
	view := decodeData[map[string]any](t, res)
	require.Equal(t, oauthOperatorID, view["oauthClientId"])

	row, _ = f.oauthRow(t, server.ID)
	require.Equal(t, oauthOperatorID, row.ClientID)
	require.NotNil(t, row.SecretID)
	var ciphertext []byte
	var secretTenant string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT ciphertext, tenant_id FROM secrets WHERE id = $1`, *row.SecretID).Scan(&ciphertext, &secretTenant))
	require.NotContains(t, string(ciphertext), oauthOperatorValue)
	require.Equal(t, f.orgs["org-a"], secretTenant)
	plain, err := f.store.Get(f.orgContext(t, "org-a"), f.pool, uuid.MustParse(*row.SecretID))
	require.NoError(t, err)
	require.Equal(t, oauthOperatorValue, plain)
	require.Contains(t, f.auditActions(t, "org-a"), "mcp.server.oauth.client.set")

	res = f.patch(t, "org-a", path, map[string]any{"oauthClientId": ""})
	require.Equal(t, http.StatusBadRequest, res.Code, "an empty client id is refused")
}

func TestMCPOAuth_OtherOrgCannotReadOrChangeTheClient(t *testing.T) {
	remote := newOAuthMCPServer(t, true)
	f := newMCPFixture(t, strings.TrimPrefix(remote.URL, "http://"))
	server := f.oauthServer(t, "org-a", remote)
	f.probe(t, "org-a", server.ID)

	path := mcpListPath + "/" + server.ID
	res := f.patch(t, "org-b", path, map[string]any{"oauthClientId": oauthOperatorID})
	require.Equal(t, http.StatusNotFound, res.Code, res.Body.String())
	row, _ := f.oauthRow(t, server.ID)
	require.Equal(t, oauthDCRClientID, row.ClientID, "org B changed nothing")

	// The same URL registered by org B gets its own row and its own registration.
	other := f.oauthServer(t, "org-b", remote)
	f.probe(t, "org-b", other.ID)
	otherRow, found := f.oauthRow(t, other.ID)
	require.True(t, found)
	require.Equal(t, f.orgs["org-b"], otherRow.Tenant)
	require.EqualValues(t, 2, remote.registrations.Load())
}

func TestMCPOAuth_OnlyOAuthServersTakeAClient(t *testing.T) {
	f := newMCPFixture(t)
	server := f.create(t, "org-a", mcpBody(mcpSlugNotes, mcpPublicURL))
	res := f.patch(t, "org-a", mcpListPath+"/"+server.ID, map[string]any{"oauthClientId": oauthOperatorID})
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
}
