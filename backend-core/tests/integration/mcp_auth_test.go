package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// openLimiter never refuses: the failure budget is unit-tested; this test is about the store.
type openLimiter struct{}

func (openLimiter) Peek(context.Context, ratelimit.Limit, string) (ratelimit.Decision, error) {
	return ratelimit.Decision{Allowed: true}, nil
}

func (openLimiter) Allow(context.Context, ratelimit.Limit, string) (ratelimit.Decision, error) {
	return ratelimit.Decision{Allowed: true}, nil
}

func TestMCPAuth_VerifyAgainstTheStore(t *testing.T) {
	f := newMCPKeyFixture(t, 10)
	ctx := context.Background()
	created := f.create(t, "org-a", f.agentA, `{"name":"a"}`)
	secret := created["secret"].(string)
	repo := mcprepository.NewKeyRepo()
	svc := mcpservice.NewMCPAuthService(mcpservice.MCPAuthServiceParams{
		DB: f.pool, Keys: repo, Agents: widgetAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}, Failures: openLimiter{},
		ClientIP: func(*http.Request) string { return "203.0.113.1" },
		Cfg:      config.MCPServerConfig{AuthFailuresPerIPPerMinute: 5, LastUsedResolution: time.Minute}, Now: time.Now,
	})
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/mcp/v1/agents/"+f.agentA.String(), nil)
		r.SetPathValue(mcpservice.PathParamAgentID, f.agentA.String())
		return r
	}

	info, err := svc.Verify(ctx, secret, request())
	require.NoError(t, err)
	caller, ok := mcpservice.CallerFrom(info)
	require.True(t, ok)
	require.Equal(t, "org-a", caller.TenantID)
	require.Equal(t, f.agentA, caller.AgentID)
	var touched *time.Time
	require.NoError(t, f.pool.QueryRow(ctx, `SELECT last_used_at FROM agent_mcp_keys WHERE id = $1`, caller.KeyID).Scan(&touched))
	require.NotNil(t, touched, "the first verify records last use")

	// Revoked: the very next call is refused.
	res := send(f.router, http.MethodPost, mcpPath("org-a", f.agentA, "/"+caller.KeyID.String()+"/revoke"), "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	_, err = svc.Verify(ctx, secret, request())
	require.ErrorIs(t, err, auth.ErrInvalidToken)

	// Deleted Agent (the key cascades with it): still 401, never an error of another kind.
	second := f.create(t, "org-a", f.agentA, `{"name":"b"}`)
	_, err = svc.Verify(ctx, second["secret"].(string), request())
	require.NoError(t, err)
	require.NoError(t, agentrepository.NewAgentRepo().DeleteAgent(tenant.WithID(ctx, "org-a"), f.pool, f.agentA))
	_, err = svc.Verify(ctx, second["secret"].(string), request())
	require.ErrorIs(t, err, auth.ErrInvalidToken)
}
