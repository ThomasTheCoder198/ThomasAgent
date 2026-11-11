package model_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestAuthTypeOf(t *testing.T) {
	require.Equal(t, model.AuthOAuth, model.AuthTypeOf([]string{"oauth2"}))
	require.Equal(t, model.AuthOAuth, model.AuthTypeOf([]string{"API_KEY", "OAUTH2"}), "oauth is preferred when both exist")
	require.Equal(t, model.AuthAPIKey, model.AuthTypeOf([]string{"BEARER_TOKEN"}))
	require.Equal(t, model.AuthNone, model.AuthTypeOf([]string{"NO_AUTH"}))
	require.Equal(t, model.AuthNone, model.AuthTypeOf(nil), "Composio leaves auth_schemes empty for a toolkit that needs no account")
	require.Equal(t, model.AuthOther, model.AuthTypeOf([]string{"DCR_OAUTH"}))
}

func TestStateOf(t *testing.T) {
	active := model.Account{Status: model.AccountActive, Label: "me"}
	expired := model.Account{Status: "EXPIRED"}
	cases := map[string]struct {
		auth     model.AuthType
		enabled  bool
		accounts []model.Account
		want     model.ToolkitStatus
	}{
		"nothing":                   {model.AuthOAuth, false, nil, model.ToolkitStatus{State: model.ToolkitAvailable}},
		"enabled without account":   {model.AuthOAuth, true, nil, model.ToolkitStatus{State: model.ToolkitAvailable}},
		"connected":                 {model.AuthOAuth, true, []model.Account{active}, model.ToolkitStatus{State: model.ToolkitConnected, AccountLabel: "me"}},
		"one expired one active":    {model.AuthOAuth, true, []model.Account{expired, active}, model.ToolkitStatus{State: model.ToolkitConnected, AccountLabel: "me"}},
		"only expired":              {model.AuthOAuth, true, []model.Account{expired}, model.ToolkitStatus{State: model.ToolkitNeedsReauth}},
		"authorization in progress": {model.AuthOAuth, true, []model.Account{{Status: "INITIATED"}}, model.ToolkitStatus{State: model.ToolkitAvailable}},
		"no auth enabled":           {model.AuthNone, true, nil, model.ToolkitStatus{State: model.ToolkitEnabled}},
		"no auth off":               {model.AuthNone, false, nil, model.ToolkitStatus{State: model.ToolkitAvailable}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, c.want, model.StateOf(c.auth, c.enabled, c.accounts))
		})
	}
}

func TestNormalizeToolkitSlug(t *testing.T) {
	got, err := model.NormalizeToolkitSlug("github")
	require.NoError(t, err)
	require.Equal(t, "github", got)
	for _, bad := range []string{"", "GitHub", "a b", "../x"} {
		_, err = model.NormalizeToolkitSlug(bad)
		require.ErrorIs(t, err, errors.ErrComposioToolkitNotFound, bad)
	}
}

func TestStateOf_ASignInThatNeverCompletedIsNoAccount(t *testing.T) {
	never := model.Account{Status: "EXPIRED", NeverAuthorized: true}
	failed := model.Account{Status: "FAILED"}
	lapsed := model.Account{Status: "EXPIRED"}
	require.Equal(t, model.ToolkitStatus{State: model.ToolkitAvailable}, model.StateOf(model.AuthOAuth, true, []model.Account{never}))
	require.Equal(t, model.ToolkitStatus{State: model.ToolkitAvailable}, model.StateOf(model.AuthOAuth, true, []model.Account{failed, never}))
	require.Equal(t, model.ToolkitStatus{State: model.ToolkitNeedsReauth}, model.StateOf(model.AuthOAuth, true, []model.Account{never, lapsed}), "a once-active account that lapsed still needs re-auth")
}

func TestAccountAbandoned(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	ttl := 10 * time.Minute
	old, fresh := now.Add(-time.Hour), now.Add(-time.Minute)
	require.False(t, model.Account{Status: model.AccountActive, CreatedAt: old}.Abandoned(now, ttl))
	require.False(t, model.Account{Status: "EXPIRED", CreatedAt: old}.Abandoned(now, ttl), "lapsed credentials are the user's")
	require.False(t, model.Account{Status: "INACTIVE", CreatedAt: old}.Abandoned(now, ttl))
	require.True(t, model.Account{Status: "FAILED", CreatedAt: fresh}.Abandoned(now, ttl))
	require.True(t, model.Account{Status: "EXPIRED", NeverAuthorized: true, CreatedAt: old}.Abandoned(now, ttl))
	require.True(t, model.Account{Status: "INITIATED", CreatedAt: old}.Abandoned(now, ttl))
	require.False(t, model.Account{Status: "INITIATED", CreatedAt: fresh}.Abandoned(now, ttl), "sign-in window still open")
}
