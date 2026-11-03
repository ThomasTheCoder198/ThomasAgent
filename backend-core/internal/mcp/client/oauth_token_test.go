package client_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
)

const (
	tokenTestVerifier = "verifier-marker-0123456789-abcdefghijklmnopqrstuvwxyz"
	tokenTestCode     = "code-marker-4417"
	tokenTestAccess   = "access-marker-9921"
	tokenTestRefresh  = "refresh-marker-9922"
)

func TestOAuthToken_AuthorizationURLCarriesPKCEAndTheResource(t *testing.T) {
	c := mcpclient.NewOAuthTokenClient(http.DefaultClient, oauthTestTimeout, nil)
	raw := c.AuthorizationURL(mcpmodel.AuthorizationRequest{AuthorizationEndpoint: "https://as.example/authorize", ClientID: "client-1",
		RedirectURL: oauthRedirectURL, State: "state-1", Verifier: tokenTestVerifier, Scopes: []string{"notes", "read"}, Resource: "https://mcp.example/mcp"})
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	q := parsed.Query()
	digest := sha256.Sum256([]byte(tokenTestVerifier))
	require.Equal(t, base64.RawURLEncoding.EncodeToString(digest[:]), q.Get("code_challenge"))
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, "code", q.Get("response_type"))
	require.Equal(t, "client-1", q.Get("client_id"))
	require.Equal(t, oauthRedirectURL, q.Get("redirect_uri"))
	require.Equal(t, "state-1", q.Get("state"))
	require.Equal(t, "notes read", q.Get("scope"))
	require.Equal(t, "https://mcp.example/mcp", q.Get("resource"))
	require.NotContains(t, raw, tokenTestVerifier, "the verifier never travels in the authorization URL")
}

func TestOAuthToken_AuthorizationURLWithoutScopesSendsNone(t *testing.T) {
	c := mcpclient.NewOAuthTokenClient(http.DefaultClient, oauthTestTimeout, nil)
	raw := c.AuthorizationURL(mcpmodel.AuthorizationRequest{AuthorizationEndpoint: "https://as.example/authorize", ClientID: "c",
		RedirectURL: oauthRedirectURL, State: "s", Verifier: tokenTestVerifier, Resource: "https://mcp.example/mcp"})
	require.NotContains(t, raw, "scope=")
}

func TestOAuthToken_ExchangeSendsTheVerifierAndReturnsTheTokens(t *testing.T) {
	var form url.Values
	var authHeader string
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form, authHeader = r.PostForm, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"` + tokenTestAccess + `","token_type":"Bearer","expires_in":60,"refresh_token":"` + tokenTestRefresh + `","scope":"notes"}`))
	}))
	t.Cleanup(as.Close)
	c := mcpclient.NewOAuthTokenClient(guarded(t, as), oauthTestTimeout, nil)
	set, err := c.Exchange(t.Context(), mcpmodel.TokenExchange{TokenEndpoint: as.URL + "/token", ClientID: "client-1", RedirectURL: oauthRedirectURL,
		Code: tokenTestCode, Verifier: tokenTestVerifier, Resource: "https://mcp.example/mcp"})
	require.NoError(t, err)
	require.Equal(t, tokenTestAccess, set.AccessToken)
	require.Equal(t, tokenTestRefresh, set.RefreshToken)
	require.Equal(t, "notes", set.Scope)
	require.NotNil(t, set.ExpiresAt)
	require.Equal(t, "authorization_code", form.Get("grant_type"))
	require.Equal(t, tokenTestCode, form.Get("code"))
	require.Equal(t, tokenTestVerifier, form.Get("code_verifier"))
	require.Equal(t, oauthRedirectURL, form.Get("redirect_uri"))
	require.Equal(t, "https://mcp.example/mcp", form.Get("resource"))
	require.Equal(t, "client-1", form.Get("client_id"), "a public client names itself in the body")
	require.Empty(t, authHeader)
}

func TestOAuthToken_ExchangeErrorsMapToTheCatalog(t *testing.T) {
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"leaky detail"}`))
	}))
	t.Cleanup(as.Close)
	c := mcpclient.NewOAuthTokenClient(guarded(t, as), oauthTestTimeout, nil)
	_, err := c.Exchange(t.Context(), mcpmodel.TokenExchange{TokenEndpoint: as.URL + "/token", ClientID: "c", RedirectURL: oauthRedirectURL, Code: tokenTestCode, Verifier: tokenTestVerifier})
	require.ErrorIs(t, err, errors.ErrMCPOAuthFailed)
	require.NotContains(t, err.Error(), "leaky detail")
}

func TestOAuthToken_ExchangeRefusesAPrivateTokenEndpoint(t *testing.T) {
	as := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the guard must stop the request") }))
	t.Cleanup(as.Close)
	c := mcpclient.NewOAuthTokenClient(guarded(t), oauthTestTimeout, nil) // nothing allowlisted
	_, err := c.Exchange(t.Context(), mcpmodel.TokenExchange{TokenEndpoint: as.URL + "/token", ClientID: "c", RedirectURL: oauthRedirectURL, Code: tokenTestCode, Verifier: tokenTestVerifier})
	require.ErrorIs(t, err, errors.ErrMCPDestinationRejected)
}

func TestOAuthToken_RefreshSendsTheRefreshGrantAndReturnsTheNewTokens(t *testing.T) {
	var form url.Values
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"` + tokenTestAccess + `","token_type":"Bearer","expires_in":60,"refresh_token":"rotated-marker-3","scope":"notes"}`))
	}))
	t.Cleanup(as.Close)
	c := mcpclient.NewOAuthTokenClient(guarded(t, as), oauthTestTimeout, nil)
	set, err := c.Refresh(t.Context(), mcpmodel.TokenRefresh{TokenEndpoint: as.URL + "/token", ClientID: "client-1", RefreshToken: tokenTestRefresh})
	require.NoError(t, err)
	require.Equal(t, tokenTestAccess, set.AccessToken)
	require.Equal(t, "rotated-marker-3", set.RefreshToken)
	require.NotNil(t, set.ExpiresAt)
	require.Equal(t, "refresh_token", form.Get("grant_type"))
	require.Equal(t, tokenTestRefresh, form.Get("refresh_token"))
	require.Equal(t, "client-1", form.Get("client_id"))
}

func TestOAuthToken_ARefusedRefreshIsTheOAuthFailureWithoutTheServersText(t *testing.T) {
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"leaky detail"}`))
	}))
	t.Cleanup(as.Close)
	c := mcpclient.NewOAuthTokenClient(guarded(t, as), oauthTestTimeout, nil)
	_, err := c.Refresh(t.Context(), mcpmodel.TokenRefresh{TokenEndpoint: as.URL + "/token", ClientID: "c", RefreshToken: tokenTestRefresh})
	require.ErrorIs(t, err, errors.ErrMCPOAuthFailed)
	require.NotContains(t, err.Error(), "leaky detail")
}

func TestOAuthToken_RefreshLogsNoToken(t *testing.T) {
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"` + tokenTestAccess + `","token_type":"Bearer"}`))
	}))
	t.Cleanup(as.Close)
	var buf bytes.Buffer
	c := mcpclient.NewOAuthTokenClient(guarded(t, as), oauthTestTimeout, slog.New(slog.NewJSONHandler(&buf, nil)))
	_, err := c.Refresh(t.Context(), mcpmodel.TokenRefresh{TokenEndpoint: as.URL + "/token", ClientID: "c", RefreshToken: tokenTestRefresh})
	require.NoError(t, err)
	require.Contains(t, buf.String(), "refresh")
	require.NotContains(t, buf.String(), tokenTestAccess)
	require.NotContains(t, buf.String(), tokenTestRefresh)
}

func TestOAuthToken_NoTokenCodeOrVerifierIsLogged(t *testing.T) {
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"` + tokenTestAccess + `","token_type":"Bearer","refresh_token":"` + tokenTestRefresh + `"}`))
	}))
	t.Cleanup(as.Close)
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := mcpclient.NewOAuthTokenClient(guarded(t, as), oauthTestTimeout, log)
	_, err := c.Exchange(t.Context(), mcpmodel.TokenExchange{TokenEndpoint: as.URL + "/token", ClientID: "c", ClientSecret: "secret-marker-5", RedirectURL: oauthRedirectURL, Code: tokenTestCode, Verifier: tokenTestVerifier})
	require.NoError(t, err)
	_, _ = c.Exchange(t.Context(), mcpmodel.TokenExchange{TokenEndpoint: "http://127.0.0.1:1/token", ClientID: "c", RedirectURL: oauthRedirectURL, Code: tokenTestCode, Verifier: tokenTestVerifier})
	out := buf.String()
	require.Contains(t, out, "mcp oauth")
	require.Contains(t, out, "duration_ms")
	for _, secret := range []string{tokenTestAccess, tokenTestRefresh, tokenTestCode, tokenTestVerifier, "secret-marker-5"} {
		require.NotContains(t, out, secret)
	}
}
