package service

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// fakeLimiter counts hits per (limit name, identity) like the Redis one and never expires them.
type fakeLimiter struct {
	hits map[string]int
	err  error
}

func newFakeLimiter() *fakeLimiter { return &fakeLimiter{hits: map[string]int{}} }

func (f *fakeLimiter) Allow(_ context.Context, limit ratelimit.Limit, identity string) (ratelimit.Decision, error) {
	if f.err != nil {
		return ratelimit.Decision{}, f.err
	}
	f.hits[limit.Name+"|"+identity]++
	if f.hits[limit.Name+"|"+identity] > limit.Max {
		return ratelimit.Decision{RetryAfter: 30 * time.Second}, nil
	}
	return ratelimit.Decision{Allowed: true}, nil
}

func (f *fakeLimiter) Peek(_ context.Context, limit ratelimit.Limit, identity string) (ratelimit.Decision, error) {
	if f.err != nil {
		return ratelimit.Decision{}, f.err
	}
	if f.hits[limit.Name+"|"+identity] > limit.Max {
		return ratelimit.Decision{RetryAfter: 30 * time.Second}, nil
	}
	return ratelimit.Decision{Allowed: true}, nil
}

type authFixture struct {
	svc     MCPAuthService
	repo    *fakeKeyRepo
	limiter *fakeLimiter
	agents  map[uuid.UUID]bool
	agent   uuid.UUID
	key     model.Key
	secret  string
	now     time.Time
}

const testClientIP = "203.0.113.9"

func newAuthFixture(t *testing.T) *authFixture {
	t.Helper()
	f := &authFixture{agent: uuid.New(), now: time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC), limiter: newFakeLimiter()}
	f.repo = newFakeKeyRepo(func() time.Time { return f.now })
	f.agents = map[uuid.UUID]bool{f.agent: true}
	secret, prefix, err := model.NewSecret(&seqReader{})
	require.NoError(t, err)
	f.secret = secret
	f.key = f.addKey(secret, prefix, testOrg, f.agent, nil, nil)
	f.svc = NewMCPAuthService(MCPAuthServiceParams{
		Keys: f.repo, Agents: fakeAgents{known: f.agents}, Failures: f.limiter,
		ClientIP: func(*http.Request) string { return testClientIP },
		Cfg:      config.MCPServerConfig{AuthFailuresPerIPPerMinute: 2, LastUsedResolution: time.Minute},
		Now:      func() time.Time { return f.now },
	})
	return f
}

func (f *authFixture) addKey(secret, prefix, org string, agent uuid.UUID, expires, revoked *time.Time) model.Key {
	k := model.Key{ID: uuid.New(), AgentID: agent, TenantID: org, Name: prefix + org, Prefix: prefix, ExpiresAt: expires, RevokedAt: revoked}
	f.repo.keys[k.ID] = k
	f.repo.hashes[string(model.HashSecret(secret))] = k.ID
	return k
}

func (f *authFixture) request(agent uuid.UUID) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/mcp/v1/agents/"+agent.String(), nil)
	r.SetPathValue(PathParamAgentID, agent.String())
	return r
}

func TestVerify_Success(t *testing.T) {
	f := newAuthFixture(t)
	info, err := f.svc.Verify(context.Background(), f.secret, f.request(f.agent))
	require.NoError(t, err)
	require.Equal(t, f.key.ID.String(), info.UserID)
	require.True(t, info.Expiration.After(f.now.AddDate(10, 0, 0)), "no key expiry means far future")
	caller, ok := CallerFrom(info)
	require.True(t, ok)
	require.Equal(t, f.key.ID, caller.KeyID)
	require.Equal(t, f.agent, caller.AgentID)
	require.Equal(t, testOrg, caller.TenantID)
	require.Equal(t, f.key.ID, caller.Key.ID)

	expires := f.now.Add(time.Hour)
	k := f.addKey("mcp_"+"B"+f.secret[5:], "mcp_Bxxx", testOrg, f.agent, &expires, nil)
	info, err = f.svc.Verify(context.Background(), "mcp_"+"B"+f.secret[5:], f.request(f.agent))
	require.NoError(t, err)
	require.True(t, expires.Equal(info.Expiration))
	require.Equal(t, k.ID.String(), info.UserID)

	_, ok = CallerFrom(nil)
	require.False(t, ok)
	_, ok = CallerFrom(&auth.TokenInfo{})
	require.False(t, ok)
}

func TestVerify_AllFailuresLookTheSame(t *testing.T) {
	f := newAuthFixture(t)
	past := f.now.Add(-time.Minute)
	otherAgent := uuid.New()
	f.agents[otherAgent] = true
	revokedSecret, _, _ := model.NewSecret(&seqReader{next: 50})
	expiredSecret, _, _ := model.NewSecret(&seqReader{next: 90})
	otherSecret, _, _ := model.NewSecret(&seqReader{next: 120})
	unknownSecret, _, _ := model.NewSecret(&seqReader{next: 150})
	f.addKey(revokedSecret, revokedSecret[:8], testOrg, f.agent, nil, &past)
	f.addKey(expiredSecret, expiredSecret[:8], testOrg, f.agent, &past, nil)
	f.addKey(otherSecret, otherSecret[:8], testOrg, otherAgent, nil, nil)

	var messages []string
	for name, call := range map[string]struct {
		secret string
		agent  uuid.UUID
	}{
		"unknown":     {unknownSecret, f.agent},
		"revoked":     {revokedSecret, f.agent},
		"expired":     {expiredSecret, f.agent},
		"other agent": {otherSecret, f.agent},
		"wrong path":  {f.secret, otherAgent},
		"malformed":   {"not-a-key", f.agent},
		"empty":       {"", f.agent},
	} {
		f.limiter.hits = map[string]int{} // keep this table clear of the failure limit
		info, err := f.svc.Verify(context.Background(), call.secret, f.request(call.agent))
		require.Nil(t, info, name)
		require.ErrorIs(t, err, auth.ErrInvalidToken, name)
		var app *errors.AppError
		require.False(t, stderrors.As(err, &app) && app.Code == errors.CodeRateLimited, name)
		messages = append(messages, err.Error())
	}
	for _, m := range messages {
		require.Equal(t, messages[0], m, "every failure reads the same")
	}
	require.NotContains(t, messages[0], f.agent.String())
}

func TestVerify_MissingPathAgentIsInvalid(t *testing.T) {
	f := newAuthFixture(t)
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	_, err := f.svc.Verify(context.Background(), f.secret, r)
	require.ErrorIs(t, err, auth.ErrInvalidToken)
	r.SetPathValue(PathParamAgentID, "not-a-uuid")
	_, err = f.svc.Verify(context.Background(), f.secret, r)
	require.ErrorIs(t, err, auth.ErrInvalidToken)
}

func TestVerify_DeletedAgentIs401(t *testing.T) {
	f := newAuthFixture(t)
	_, err := f.svc.Verify(context.Background(), f.secret, f.request(f.agent))
	require.NoError(t, err, "valid while the Agent exists")

	delete(f.agents, f.agent) // the Agent went away while a client stayed connected
	info, err := f.svc.Verify(context.Background(), f.secret, f.request(f.agent))
	require.Nil(t, info)
	require.ErrorIs(t, err, auth.ErrInvalidToken)
	require.Equal(t, 1, f.limiter.hits["mcp-auth-failures|"+testClientIP], "and it counts as a failure")
}

func TestVerify_PlatformTenantKeyIsInvalid(t *testing.T) {
	f := newAuthFixture(t)
	secret, prefix, _ := model.NewSecret(&seqReader{next: 33})
	f.addKey(secret, prefix, tenant.PlatformID, f.agent, nil, nil)
	_, err := f.svc.Verify(context.Background(), secret, f.request(f.agent))
	require.ErrorIs(t, err, auth.ErrInvalidToken)
}

func TestVerify_TooManyFailuresFromOneIPIs429(t *testing.T) {
	f := newAuthFixture(t) // 2 failures per minute per IP
	for range 2 {
		_, err := f.svc.Verify(context.Background(), "bad", f.request(f.agent))
		require.ErrorIs(t, err, auth.ErrInvalidToken)
	}
	_, err := f.svc.Verify(context.Background(), "bad", f.request(f.agent))
	require.ErrorIs(t, err, auth.ErrInvalidToken, "the failure that crosses the limit is still a 401")

	// Over the limit, even a valid key from that IP is refused before it is looked up.
	reads := f.repo.hashReads
	_, err = f.svc.Verify(context.Background(), f.secret, f.request(f.agent))
	require.ErrorIs(t, err, errors.ErrRateLimited)
	require.NotErrorIs(t, err, auth.ErrInvalidToken)
	var app *errors.AppError
	require.ErrorAs(t, err, &app)
	require.EqualValues(t, 30, app.Details["retryAfterSeconds"])
	require.Equal(t, reads, f.repo.hashReads)

	// Another address is unaffected, and a valid call never counts as a failure.
	g := newAuthFixture(t)
	for range 5 {
		_, err := g.svc.Verify(context.Background(), g.secret, g.request(g.agent))
		require.NoError(t, err)
	}
	require.Empty(t, g.limiter.hits)
}

func TestVerify_LimiterFailureFailsClosed(t *testing.T) {
	f := newAuthFixture(t)
	f.limiter.err = errors.ErrInternalError
	info, err := f.svc.Verify(context.Background(), f.secret, f.request(f.agent))
	require.Nil(t, info)
	require.Error(t, err)
	require.NotErrorIs(t, err, auth.ErrInvalidToken)
}

func TestVerify_TouchesLastUsedAtMostOncePerResolution(t *testing.T) {
	f := newAuthFixture(t)
	verify := func() {
		_, err := f.svc.Verify(context.Background(), f.secret, f.request(f.agent))
		require.NoError(t, err)
	}
	verify()
	verify()
	verify()
	require.Equal(t, 1, f.repo.touches)

	f.now = f.now.Add(30 * time.Second)
	verify()
	require.Equal(t, 1, f.repo.touches, "still inside the resolution")

	f.now = f.now.Add(31 * time.Second)
	verify()
	require.Equal(t, 2, f.repo.touches)
}
