package client

import (
	"bytes"
	"context"
	stderrors "errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"golang.org/x/oauth2"
)

func TestOAuthClient_PKCEExchangeRefreshAndEmail(t *testing.T) {
	var logs bytes.Buffer
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Request-Id"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/userinfo" {
			assert.Equal(t, "Bearer synthetic-access", r.Header.Get("Authorization"))
			_, _ = w.Write([]byte(`{"email":"operator@example.test"}`))
			return
		}
		_ = r.ParseForm()
		if r.Form.Get("grant_type") == "authorization_code" {
			assert.Equal(t, "verifier", r.Form.Get("code_verifier"))
		}
		_, _ = w.Write([]byte(`{"access_token":"synthetic-access","refresh_token":"synthetic-refresh","token_type":"Bearer","expires_in":3600}`))
	}))
	defer server.Close()
	c := NewOAuthClient(OAuthClientConfig{ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/callback", AuthURL: server.URL + "/auth", TokenURL: server.URL + "/token", UserInfoURL: server.URL + "/userinfo", Timeout: time.Second}, server.Client(), slog.New(slog.NewJSONHandler(&logs, nil)))
	auth, _ := url.Parse(c.AuthorizationURL("state", "verifier"))
	q := auth.Query()
	require.Equal(t, oauth2.S256ChallengeFromVerifier("verifier"), q.Get("code_challenge"))
	require.Equal(t, "offline", q.Get("access_type"))
	require.Contains(t, q.Get("scope"), "drive.file")
	token, err := c.Exchange(context.Background(), "code", "verifier")
	require.NoError(t, err)
	email, err := c.Email(context.Background(), token.AccessToken)
	require.NoError(t, err)
	require.Equal(t, "operator@example.test", email)
	_, err = c.Refresh(context.Background(), token.RefreshToken)
	require.NoError(t, err)
	for _, secret := range []string{"synthetic-access", "synthetic-refresh", "verifier", "secret"} {
		require.NotContains(t, logs.String(), secret)
	}
}

func TestOAuthClient_InvalidGrantAndSafeErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"synthetic-refresh"}`))
	}))
	defer server.Close()
	c := NewOAuthClient(OAuthClientConfig{TokenURL: server.URL, Timeout: time.Second}, server.Client(), nil)
	_, err := c.Refresh(context.Background(), "synthetic-refresh")
	if !stderrors.Is(err, errors.ErrGoogleAuthRequired) || strings.Contains(err.Error(), "synthetic-refresh") {
		t.Fatal(err)
	}
	_, err = c.Exchange(context.Background(), "synthetic-code", "verifier")
	if !stderrors.Is(err, errors.ErrGoogleOAuthFailed) {
		t.Fatal(err)
	}
}

func TestOAuthClient_RevokeSendsTheTokenInTheBodyOnly(t *testing.T) {
	var logs bytes.Buffer
	var gotQuery, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_ = r.ParseForm()
		gotBody = r.Form.Get("token")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	c := NewOAuthClient(OAuthClientConfig{RevokeURL: server.URL, Timeout: time.Second}, server.Client(), slog.New(slog.NewJSONHandler(&logs, nil)))
	require.NoError(t, c.Revoke(context.Background(), "synthetic-refresh"))
	require.Equal(t, "synthetic-refresh", gotBody)
	require.Empty(t, gotQuery, "a token in the URL would reach access logs")
	require.NotContains(t, logs.String(), "synthetic-refresh")

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) }))
	defer failing.Close()
	c = NewOAuthClient(OAuthClientConfig{RevokeURL: failing.URL, Timeout: time.Second}, failing.Client(), nil)
	require.ErrorIs(t, c.Revoke(context.Background(), "t"), errors.ErrGoogleOAuthFailed)
}

func TestOAuthClient_SignInURLAndIdentity(t *testing.T) {
	var logs bytes.Buffer
	reply := `{"sub":"sub-1","email":"Member@Example.test","email_verified":true,"name":"Member One"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(reply))
	}))
	defer server.Close()
	c := NewOAuthClient(OAuthClientConfig{ClientID: "client", ClientSecret: "secret", RedirectURL: "http://localhost/cb", AuthURL: server.URL + "/auth",
		TokenURL: server.URL + "/token", UserInfoURL: server.URL + "/userinfo", Scopes: []string{"openid", "email", "profile"}, Timeout: time.Second},
		server.Client(), slog.New(slog.NewJSONHandler(&logs, nil)))
	parsed, err := url.Parse(c.SignInURL("state", "verifier"))
	require.NoError(t, err)
	q := parsed.Query()
	require.Equal(t, oauth2.S256ChallengeFromVerifier("verifier"), q.Get("code_challenge"))
	require.Equal(t, "S256", q.Get("code_challenge_method"))
	require.Equal(t, "openid email profile", q.Get("scope"))
	require.Empty(t, q.Get("access_type"), "sign-in must not ask for a refresh token")
	identity, err := c.Identity(context.Background(), "access")
	require.NoError(t, err)
	require.Equal(t, Identity{Subject: "sub-1", Email: "Member@Example.test", EmailVerified: true, Name: "Member One"}, identity)

	reply = `{"sub":"sub-1","email":"m@example.test","email_verified":"true"}`
	identity, err = c.Identity(context.Background(), "access")
	require.NoError(t, err)
	require.True(t, identity.EmailVerified, "the legacy string form counts")
	reply = `{"sub":"sub-1","email":"m@example.test"}`
	identity, err = c.Identity(context.Background(), "access")
	require.NoError(t, err)
	require.False(t, identity.EmailVerified, "a missing flag is not verified")
	reply = `{"email":"m@example.test","email_verified":true}`
	_, err = c.Identity(context.Background(), "access")
	require.True(t, stderrors.Is(err, errors.ErrGoogleOAuthFailed), "no sub is a failed authorization")
	require.NotContains(t, logs.String(), "example.test")
}
