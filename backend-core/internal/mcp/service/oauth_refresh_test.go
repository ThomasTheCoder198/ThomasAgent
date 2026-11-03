package service_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
)

const (
	refreshSkew      = 60 * time.Second
	refreshedAccess  = "access-refreshed-5501"
	refreshedRefresh = "refresh-rotated-5502"
)

// refresherFake records what the service sends to the token endpoint.
type refresherFake struct {
	got []mcpmodel.TokenRefresh
	set mcpmodel.OAuthTokenSet
	err error
}

func (r *refresherFake) Refresh(_ context.Context, req mcpmodel.TokenRefresh) (mcpmodel.OAuthTokenSet, error) {
	r.got = append(r.got, req)
	return r.set, r.err
}

// lockerFake is the per-server lock in memory: busy answers the first n attempts with "held by another run", and
// onBusy runs at each of them (the other run finishing its refresh).
type lockerFake struct {
	keys     []string
	released int
	busy     int
	onBusy   func()
}

func (l *lockerFake) Lock(_ context.Context, key string, _ time.Duration) (func(), bool, error) {
	if l.busy > 0 {
		l.busy--
		if l.onBusy != nil {
			l.onBusy()
		}
		return nil, false, nil
	}
	l.keys = append(l.keys, key)
	return func() { l.released++ }, true, nil
}

type refreshRig struct {
	*flowRig
	refresher *refresherFake
	locker    *lockerFake
	logs      *bytes.Buffer
}

// newRefreshRig connects the server through the real callback with an access token that lives for lifetime.
func newRefreshRig(t *testing.T, lifetime time.Duration, withRefreshToken bool) *refreshRig {
	t.Helper()
	r := newFlowRig(t)
	rr := &refreshRig{flowRig: r, refresher: &refresherFake{}, locker: &lockerFake{}, logs: &bytes.Buffer{}}
	rr.refresher.set = mcpmodel.OAuthTokenSet{AccessToken: refreshedAccess, RefreshToken: refreshedRefresh, Scope: "notes"}
	expires := r.now.Add(lifetime)
	r.ex.set = mcpmodel.OAuthTokenSet{AccessToken: flowAccessValue, ExpiresAt: &expires, Scope: "notes"}
	if withRefreshToken {
		r.ex.set.RefreshToken = flowRefreshValue
	}
	f := r.o.fakes
	r.svc = mcpservice.NewOAuthService(f, r.o, r.o, fakeVault{f}, f, f, oauthRedirect, mcpservice.WithAuthorizationFlow(mcpservice.OAuthFlow{
		States: r.states, Tokens: r.tokens, Exchanger: r.ex, StateTTL: flowStateTTL, Now: func() time.Time { return r.now },
		Refresher: rr.refresher, Locker: rr.locker, RefreshSkew: refreshSkew, LockTTL: time.Minute, Log: slog.New(slog.NewJSONHandler(rr.logs, nil))}))
	_, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: r.start(t), Code: flowCode})
	require.NoError(t, err)
	return rr
}

func (r *refreshRig) stored() mcpmodel.Server { return r.o.servers[r.server.ID] }

func TestOAuthRefresh_ATokenInsideTheSkewIsRefreshedAndRotated(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	before := r.tokens.tokens[r.server.ID]

	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, refreshedAccess, value)
	require.Len(t, r.refresher.got, 1)
	require.Equal(t, flowRefreshValue, r.refresher.got[0].RefreshToken)
	require.Equal(t, "client-1", r.refresher.got[0].ClientID)
	require.Equal(t, issuerOne+"/token", r.refresher.got[0].TokenEndpoint)

	after := r.tokens.tokens[r.server.ID]
	require.NotEqual(t, before.AccessSecretID, after.AccessSecretID)
	require.NotNil(t, after.RefreshSecretID)
	require.Equal(t, refreshedRefresh, r.o.vault[*after.RefreshSecretID], "the rotated refresh token replaces the old one")
	require.NotContains(t, r.o.vault, before.AccessSecretID)
	require.Equal(t, []string{"lock:mcp-oauth:" + r.server.ID.String()}, r.locker.keys)
	require.Equal(t, 1, r.locker.released)
}

func TestOAuthRefresh_AFreshTokenIsNotRefreshed(t *testing.T) {
	r := newRefreshRig(t, 10*time.Minute, true)
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, flowAccessValue, value)
	require.Empty(t, r.refresher.got)
	require.Empty(t, r.locker.keys, "no lock for a token that needs no refresh")
}

func TestOAuthRefresh_AServerThatNamedNoLifetimeNeverRefreshes(t *testing.T) {
	r := newRefreshRig(t, time.Hour, true)
	token := r.tokens.tokens[r.server.ID]
	token.ExpiresAt = nil
	r.tokens.tokens[r.server.ID] = token
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, flowAccessValue, value)
	require.Empty(t, r.refresher.got)
}

func TestOAuthRefresh_WithoutANewRefreshTokenTheOldOneStays(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	r.refresher.set = mcpmodel.OAuthTokenSet{AccessToken: refreshedAccess}
	_, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	after := r.tokens.tokens[r.server.ID]
	require.NotNil(t, after.RefreshSecretID)
	require.Equal(t, flowRefreshValue, r.o.vault[*after.RefreshSecretID])
	require.Equal(t, "notes", after.Scope, "the scope is kept when the answer names none")
}

func TestOAuthRefresh_ARunThatLostTheLockUsesTheTokenTheWinnerStored(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	r.locker.busy = 1
	r.locker.onBusy = func() {
		// The other run's refresh lands while this one waits for the lock.
		access, _ := fakeVault{r.o.fakes}.Put(t.Context(), nil, "access-by-winner-1")
		expires := r.now.Add(time.Hour)
		old := r.tokens.tokens[r.server.ID]
		r.tokens.tokens[r.server.ID] = mcpmodel.OAuthToken{ServerID: r.server.ID, AccessSecretID: access, RefreshSecretID: old.RefreshSecretID, ExpiresAt: &expires}
	}
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, "access-by-winner-1", value)
	require.Empty(t, r.refresher.got, "the lock holder refreshed once; this run did not")
	require.Empty(t, r.locker.keys)
}

func TestOAuthRefresh_ARejectedRefreshNeedsAuthorizationAndDeletesNothing(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	r.refresher.err = errors.ErrMCPOAuthFailed
	before := r.tokens.tokens[r.server.ID]
	vaultSize := len(r.o.vault)

	_, err := r.svc.AccessToken(r.ctx(), r.server)
	requireCode(t, err, errors.CodeMCPAuthRequired)
	require.Equal(t, mcpmodel.StatusAuthRequired, r.stored().Status)
	require.Equal(t, string(errors.CodeMCPAuthRequired), r.stored().LastErrorCode)
	require.Equal(t, before, r.tokens.tokens[r.server.ID], "a failed refresh keeps the stored token row")
	require.Len(t, r.o.vault, vaultSize)
	require.Equal(t, 1, r.locker.released)
}

func TestOAuthRefresh_AnExpiredTokenWithoutARefreshTokenNeedsAuthorization(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, false)
	r.now = r.now.Add(time.Minute)
	_, err := r.svc.AccessToken(r.ctx(), r.server)
	requireCode(t, err, errors.CodeMCPAuthRequired)
	require.Equal(t, mcpmodel.StatusAuthRequired, r.stored().Status)
	require.Empty(t, r.refresher.got)
}

func TestOAuthRefresh_ATokenInsideTheSkewWithoutARefreshTokenStillWorks(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, false)
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, flowAccessValue, value)
	require.NotEqual(t, mcpmodel.StatusAuthRequired, r.stored().Status)
}

func TestOAuthRefresh_AnUnreachableTokenEndpointKeepsAStillValidToken(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	r.refresher.err = errors.ErrMCPUnavailable
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, flowAccessValue, value, "the token has 30s left: use it, the next call tries again")
	require.NotEqual(t, mcpmodel.StatusAuthRequired, r.stored().Status)
}

func TestOAuthRefresh_AnUnreachableTokenEndpointFailsAnExpiredTokenWithoutAuthRequired(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	r.now = r.now.Add(time.Minute)
	r.refresher.err = errors.ErrMCPUnavailable
	_, err := r.svc.AccessToken(r.ctx(), r.server)
	requireCode(t, err, errors.CodeMCPUnavailable)
	require.NotEqual(t, mcpmodel.StatusAuthRequired, r.stored().Status, "a network failure is not a revoked grant")
}

func TestOAuthRenew_RefreshesATokenThatHasNotExpired(t *testing.T) {
	r := newRefreshRig(t, 10*time.Minute, true)
	require.NoError(t, r.svc.RenewAccessToken(r.ctx(), r.server))
	require.Len(t, r.refresher.got, 1, "a 401 proved the token dead before its expiry")
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, refreshedAccess, value)
}

func TestOAuthRenew_ARejectedGrantNeedsAuthorization(t *testing.T) {
	r := newRefreshRig(t, 10*time.Minute, true)
	r.refresher.err = errors.ErrMCPOAuthFailed
	requireCode(t, r.svc.RenewAccessToken(r.ctx(), r.server), errors.CodeMCPAuthRequired)
	require.Equal(t, mcpmodel.StatusAuthRequired, r.stored().Status)
}

func TestOAuthRenew_WithoutAStoredTokenNeedsAuthorization(t *testing.T) {
	r := newRefreshRig(t, 10*time.Minute, true)
	other := r.server
	other.ID = uuid.New()
	requireCode(t, r.svc.RenewAccessToken(r.ctx(), other), errors.CodeMCPAuthRequired)
}

func TestOAuthRefresh_TheLogLineCarriesNoToken(t *testing.T) {
	r := newRefreshRig(t, 30*time.Second, true)
	_, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	out := r.logs.String()
	require.Contains(t, out, "mcp oauth token refreshed")
	require.Contains(t, out, "duration_ms")
	for _, secret := range []string{flowAccessValue, flowRefreshValue, refreshedAccess, refreshedRefresh} {
		require.NotContains(t, out, secret)
	}
}
