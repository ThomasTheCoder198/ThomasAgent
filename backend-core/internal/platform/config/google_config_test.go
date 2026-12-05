package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGoogleDefaults_AreTheAmendedOnes(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	g := cfg.Google
	require.Equal(t, "http://localhost:3000/api/v1/google/oauth/callback", g.RedirectURL)
	require.Equal(t, "http://localhost:3000/google/connected", g.ConnectedURL)
	require.Equal(t, 10*time.Minute, g.OAuthStateTTL)
	require.Equal(t, 60*time.Second, g.RefreshSkew)
	require.Equal(t, time.Hour, g.SyncInterval)
	require.Equal(t, 100, g.SyncBatch)
	require.Empty(t, g.ClientID, "Google stays off until the owner supplies an OAuth client")
	require.False(t, g.Configured())
}

func TestGoogleConfigured_NeedsTheClientAndTheSecret(t *testing.T) {
	good := GoogleConfig{ClientID: "id", ClientSecret: "secret", RedirectURL: "http://x/cb", ConnectedURL: "http://x/ok", OAuthStateTTL: 1, RefreshSkew: 1,
		SyncInterval: 1, SyncBatch: 1, SyncTimeout: 1, ImportTimeout: 1, HTTPTimeout: 1}
	require.True(t, good.Configured())
	require.Empty(t, good.validate())
	half := good
	half.ClientSecret = ""
	require.False(t, half.Configured())
	require.NotEmpty(t, half.validate(), "an id without its secret is a misconfiguration")
}

func TestGoogleConfig_RejectsBadValues(t *testing.T) {
	good := GoogleConfig{RedirectURL: "http://x/cb", ConnectedURL: "http://x/ok", OAuthStateTTL: 1, RefreshSkew: 1, SyncInterval: 1, SyncBatch: 1,
		SyncTimeout: 1, ImportTimeout: 1, HTTPTimeout: 1}
	require.Empty(t, good.validate())
	bad := good
	bad.SyncBatch = 0
	require.NotEmpty(t, bad.validate())
	bad = good
	bad.RefreshSkew = 0
	require.NotEmpty(t, bad.validate())
	bad = good
	bad.RedirectURL = "not a url"
	require.NotEmpty(t, bad.validate())
}

func TestGoogleLogin_DefaultRedirectAndSwitch(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "http://localhost:3000/api/v1/auth/google/callback", cfg.Google.LoginRedirectURL)
	require.Equal(t, 10*time.Minute, cfg.Auth.GoogleStateTTL)
	require.False(t, cfg.Google.LoginEnabled(), "sign-in stays off until the owner supplies an OAuth client")

	t.Setenv("CORE_GOOGLE_CLIENT_ID", "id")
	t.Setenv("CORE_GOOGLE_CLIENT_SECRET", "secret")
	t.Setenv("CORE_AUTH_GOOGLE_STATE_TTL", "3m")
	cfg, err = Load()
	require.NoError(t, err)
	require.True(t, cfg.Google.LoginEnabled())
	require.Equal(t, 3*time.Minute, cfg.Auth.GoogleStateTTL)

	cfg.Google.LoginRedirectURL = ""
	require.True(t, cfg.Google.Configured())
	require.False(t, cfg.Google.LoginEnabled(), "an empty login redirect turns only member sign-in off")
}

func TestGoogleLogin_RejectsRelativeRedirect(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_GOOGLE_LOGIN_REDIRECT_URL", "/api/v1/auth/google/callback")
	_, err := Load()
	require.ErrorContains(t, err, "CORE_GOOGLE_LOGIN_REDIRECT_URL")
}
