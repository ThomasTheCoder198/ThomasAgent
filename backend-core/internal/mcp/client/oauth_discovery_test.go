package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

const (
	oauthTestTimeout  = 2 * time.Second
	oauthTestMaxBytes = 4096
	oauthRedirectURL  = "https://core.example/api/v1/mcp/oauth/callback"
)

func hostPort(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	return parsed.Host
}

// guarded builds the real SSRF guard with only the given servers allowlisted, so the tests run the production policy.
func guarded(t *testing.T, allow ...*httptest.Server) *http.Client {
	t.Helper()
	hosts := make([]string, 0, len(allow))
	for _, srv := range allow {
		hosts = append(hosts, hostPort(t, srv.URL))
	}
	client, err := outbound.NewGuardedClientWith(outbound.GuardConfig{Timeout: oauthTestTimeout, PrivateAllowlist: hosts,
		Rejected: errors.ErrMCPDestinationRejected, Unavailable: errors.ErrMCPUnavailable, TimedOut: errors.ErrMCPUnavailable},
		&net.Resolver{}, &net.Dialer{Timeout: oauthTestTimeout})
	require.NoError(t, err)
	return client
}

type oauthFixture struct {
	mcp, as  *httptest.Server
	prm      map[string]any
	asMeta   map[string]any
	probes   []string
	probed   []byte
	wwwAuth  func(prmURL string) string
	register func(w http.ResponseWriter, r *http.Request)
	regBody  map[string]any
}

// newOAuthFixture serves an MCP server that answers 401, its protected resource metadata, and an authorization server on
// another origin (the metadata URL a server names may live anywhere the guard allows).
func newOAuthFixture(t *testing.T) *oauthFixture {
	t.Helper()
	f := &oauthFixture{}
	f.as = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(f.asMeta)
		case "/register":
			f.register(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.as.Close)
	f.mcp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mcp":
			f.probes = append(f.probes, r.Method)
			f.probed, _ = io.ReadAll(r.Body)
			w.Header().Set("WWW-Authenticate", f.wwwAuth(f.mcp.URL))
			w.WriteHeader(http.StatusUnauthorized)
		case "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource":
			_ = json.NewEncoder(w).Encode(f.prm)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.mcp.Close)
	f.prm = map[string]any{"resource": f.mcp.URL + "/mcp", "authorization_servers": []string{f.as.URL}, "scopes_supported": []string{"notes.read"}}
	f.asMeta = map[string]any{
		"issuer": f.as.URL, "authorization_endpoint": f.as.URL + "/authorize", "token_endpoint": f.as.URL + "/token",
		"registration_endpoint": f.as.URL + "/register", "code_challenge_methods_supported": []string{"S256"},
		"scopes_supported": []string{"notes.read", "notes.write"},
	}
	f.wwwAuth = func(string) string {
		return fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource/mcp"`, f.mcp.URL)
	}
	f.register = func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&f.regBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"client_id":"client-123","client_secret":"must-not-be-kept"}`))
	}
	return f
}

func (f *oauthFixture) server(transport mcpx.Transport) mcpmodel.Server {
	return mcpmodel.Server{Slug: "notes", URL: f.mcp.URL + "/mcp", Transport: transport, AuthKind: mcpmodel.AuthOAuth}
}

func (f *oauthFixture) discovery(t *testing.T, logs *bytes.Buffer, extra ...*httptest.Server) *mcpclient.OAuthDiscovery {
	t.Helper()
	servers := append([]*httptest.Server{f.mcp, f.as}, extra...)
	return mcpclient.NewOAuthDiscovery(guarded(t, servers...), oauthTestMaxBytes, oauthTestTimeout, slog.New(slog.NewJSONHandler(logs, nil)))
}

func TestOAuthDiscovery_FollowsTheChallengeToTheAuthorizationServer(t *testing.T) {
	f := newOAuthFixture(t)
	var logs bytes.Buffer
	meta, err := f.discovery(t, &logs).Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
	require.NoError(t, err)
	require.Equal(t, mcpmodel.OAuthMetadata{
		Issuer: f.as.URL, AuthorizationEndpoint: f.as.URL + "/authorize", TokenEndpoint: f.as.URL + "/token",
		RegistrationEndpoint: f.as.URL + "/register", Scopes: []string{"notes.read"}, Resource: f.mcp.URL + "/mcp",
	}, meta)
	require.Equal(t, []string{http.MethodPost}, f.probes, "a streamable HTTP server is probed with one unauthenticated POST")
	require.Contains(t, string(f.probed), `"initialize"`)
	require.NotContains(t, logs.String(), f.mcp.URL, "the boundary log carries no URL")
	require.Contains(t, logs.String(), "duration_ms")
}

func TestOAuthDiscovery_ProbesSSEWithAGet(t *testing.T) {
	f := newOAuthFixture(t)
	_, err := f.discovery(t, &bytes.Buffer{}).Discover(context.Background(), f.server(mcpx.TransportSSE))
	require.NoError(t, err)
	require.Equal(t, []string{http.MethodGet}, f.probes)
}

func TestOAuthDiscovery_FallsBackToTheWellKnownPathWithoutAChallengeParameter(t *testing.T) {
	f := newOAuthFixture(t)
	f.wwwAuth = func(string) string { return `Bearer realm="mcp"` }
	meta, err := f.discovery(t, &bytes.Buffer{}).Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
	require.NoError(t, err)
	require.Equal(t, f.as.URL, meta.Issuer)
}

func TestOAuthDiscovery_NoRegistrationEndpointLeavesItEmpty(t *testing.T) {
	f := newOAuthFixture(t)
	delete(f.asMeta, "registration_endpoint")
	meta, err := f.discovery(t, &bytes.Buffer{}).Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
	require.NoError(t, err)
	require.Empty(t, meta.RegistrationEndpoint, "the operator must then enter a client id")
}

func TestOAuthDiscovery_MalformedOrMismatchedMetadataIsOAuthFailed(t *testing.T) {
	cases := map[string]func(f *oauthFixture){
		"prm is not json": func(f *oauthFixture) {
			f.wwwAuth = func(string) string { return `Bearer resource_metadata="` + f.as.URL + `/register-garbage"` }
		},
		"prm resource differs":     func(f *oauthFixture) { f.prm["resource"] = "https://other.example/mcp" },
		"prm names no auth server": func(f *oauthFixture) { f.prm["authorization_servers"] = []string{} },
		"as issuer differs":        func(f *oauthFixture) { f.asMeta["issuer"] = "https://evil.example" },
		"as lacks token endpoint":  func(f *oauthFixture) { delete(f.asMeta, "token_endpoint") },
		"as endpoint is not http":  func(f *oauthFixture) { f.asMeta["authorization_endpoint"] = "javascript:alert(1)" },
		"as has no pkce s256":      func(f *oauthFixture) { f.asMeta["code_challenge_methods_supported"] = []string{"plain"} },
		"as lists no pkce at all":  func(f *oauthFixture) { delete(f.asMeta, "code_challenge_methods_supported") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newOAuthFixture(t)
			mutate(f)
			_, err := f.discovery(t, &bytes.Buffer{}).Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
			require.ErrorIs(t, err, errors.ErrMCPOAuthFailed)
		})
	}
}

func TestOAuthDiscovery_ServerThatDoesNotAskForAuthIsOAuthFailed(t *testing.T) {
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(open.Close)
	d := mcpclient.NewOAuthDiscovery(guarded(t, open), oauthTestMaxBytes, oauthTestTimeout, nil)
	_, err := d.Discover(context.Background(), mcpmodel.Server{URL: open.URL + "/mcp", Transport: mcpx.TransportStreamableHTTP})
	require.ErrorIs(t, err, errors.ErrMCPOAuthFailed)
}

func TestOAuthDiscovery_OversizedMetadataIsRejected(t *testing.T) {
	f := newOAuthFixture(t)
	f.prm["padding"] = string(bytes.Repeat([]byte("x"), oauthTestMaxBytes*2))
	_, err := f.discovery(t, &bytes.Buffer{}).Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
	require.ErrorIs(t, err, errors.ErrMCPOAuthFailed)
}

func TestOAuthDiscovery_PrivateMetadataUrlOutsideTheAllowlistIsRefused(t *testing.T) {
	f := newOAuthFixture(t)
	// The authorization server is a loopback address nobody allowlisted: the guard must stop the fetch.
	d := mcpclient.NewOAuthDiscovery(guarded(t, f.mcp), oauthTestMaxBytes, oauthTestTimeout, nil)
	_, err := d.Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
	require.ErrorIs(t, err, errors.ErrMCPDestinationRejected)
}

func TestOAuthDiscovery_RegisterSendsAPublicClientRequestAndKeepsOnlyTheClientID(t *testing.T) {
	f := newOAuthFixture(t)
	var logs bytes.Buffer
	clientID, err := f.discovery(t, &logs).Register(context.Background(), mcpmodel.OAuthMetadata{RegistrationEndpoint: f.as.URL + "/register"}, oauthRedirectURL)
	require.NoError(t, err)
	require.Equal(t, "client-123", clientID)
	require.Equal(t, "ThomasAgent", f.regBody["client_name"])
	require.Equal(t, []any{oauthRedirectURL}, f.regBody["redirect_uris"])
	require.Equal(t, "none", f.regBody["token_endpoint_auth_method"])
	require.Equal(t, []any{"authorization_code", "refresh_token"}, f.regBody["grant_types"])
	require.Equal(t, []any{"code"}, f.regBody["response_types"])
	require.NotContains(t, logs.String(), "must-not-be-kept")
}

func TestOAuthDiscovery_RegisterFailuresAreOAuthFailed(t *testing.T) {
	for name, handler := range map[string]func(w http.ResponseWriter, r *http.Request){
		"refused": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_redirect_uri"}`))
		},
		"no client id": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		},
		"not json": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`nope`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOAuthFixture(t)
			f.register = handler
			_, err := f.discovery(t, &bytes.Buffer{}).Register(context.Background(), mcpmodel.OAuthMetadata{RegistrationEndpoint: f.as.URL + "/register"}, oauthRedirectURL)
			require.ErrorIs(t, err, errors.ErrMCPOAuthFailed)
		})
	}
}

// The production client carries no overall timeout (the MCP dialer streams through it), so a metadata server that sends
// its headers and then stalls would hold a request or a refresh sweep until the caller gives up. Discovery bounds itself.
func TestOAuthDiscovery_AStalledMetadataBodyIsCutOff(t *testing.T) {
	f := newOAuthFixture(t)
	release := make(chan struct{})
	f.as.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-release
	})
	t.Cleanup(func() { close(release) })
	noTimeout := guarded(t, f.mcp, f.as)
	noTimeout.Timeout = 0
	const budget = 300 * time.Millisecond
	d := mcpclient.NewOAuthDiscovery(noTimeout, oauthTestMaxBytes, budget, nil)
	start := time.Now()
	_, err := d.Discover(context.Background(), f.server(mcpx.TransportStreamableHTTP))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	require.Less(t, time.Since(start), 5*time.Second)
}
