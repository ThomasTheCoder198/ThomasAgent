package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type keyFixture struct {
	svc   MCPKeyService
	repo  *fakeKeyRepo
	audit *fakeAudit
	agent uuid.UUID
	ctx   context.Context
	now   time.Time
	cfg   config.MCPServerConfig
}

func newKeyFixture(t *testing.T, mutate ...func(*config.MCPServerConfig)) *keyFixture {
	t.Helper()
	f := &keyFixture{audit: &fakeAudit{}, agent: uuid.New(), ctx: tenant.WithID(context.Background(), testOrg),
		now: time.Date(2026, 11, 14, 10, 30, 0, 0, time.UTC),
		cfg: config.MCPServerConfig{Enabled: true, PublicOrigin: "http://localhost:8086", KeyNameMaxRunes: 80, MaxKeysPerAgent: 2}}
	for _, m := range mutate {
		m(&f.cfg)
	}
	f.repo = newFakeKeyRepo(func() time.Time { return f.now })
	f.repo.agents = map[uuid.UUID]bool{f.agent: true}
	f.svc = NewMCPKeyService(MCPKeyServiceParams{
		Tx: inlineTx{}, Keys: f.repo, Agents: fakeAgents{known: map[uuid.UUID]bool{f.agent: true}}, Audit: f.audit,
		Cfg: f.cfg, Random: &seqReader{}, Now: func() time.Time { return f.now },
	})
	return f
}

func TestKeyService_CreateReturnsSecretOnceAndAudits(t *testing.T) {
	f := newKeyFixture(t)
	view, secret, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "  Claude Code "})
	require.NoError(t, err)
	require.True(t, model.IsSecretFormat(secret))
	require.Equal(t, "Claude Code", view.Key.Name)
	require.Equal(t, secret[:model.PrefixLength], view.Key.Prefix)
	require.Equal(t, model.KeyActive, view.Status)
	require.Equal(t, 1, f.repo.locked, "the Agent row is locked so the key count cannot race")

	// The table keeps the hash, never the secret.
	require.Equal(t, view.Key.ID, f.repo.hashes[string(model.HashSecret(secret))])

	require.Len(t, f.audit.events, 1)
	event := f.audit.events[0]
	require.Equal(t, "mcp_key.created", event.Action)
	require.Equal(t, view.Key.ID.String(), event.TargetID)
	require.Equal(t, map[string]any{"agentId": f.agent.String()}, event.Metadata)
	require.NotContains(t, fmt.Sprint(event), secret)
	require.NotContains(t, fmt.Sprint(event), string(model.HashSecret(secret)))

	// Reading the keys back never shows the secret again.
	page, err := f.svc.List(f.ctx, f.agent, pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.NotContains(t, fmt.Sprintf("%+v", page.Items[0]), secret)
}

func TestKeyService_CreateRefusals(t *testing.T) {
	t.Run("server disabled", func(t *testing.T) {
		f := newKeyFixture(t, func(c *config.MCPServerConfig) { c.Enabled = false })
		_, _, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "a"})
		require.ErrorIs(t, err, errors.ErrMCPServerDisabled)
		require.Empty(t, f.repo.keys)
	})
	t.Run("limit reached ignores revoked keys", func(t *testing.T) {
		f := newKeyFixture(t)
		first, _, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "a"})
		require.NoError(t, err)
		_, _, err = f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "b"})
		require.NoError(t, err)
		_, _, err = f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "c"})
		require.ErrorIs(t, err, errors.ErrMCPKeyLimitReached)
		_, err = f.svc.Revoke(f.ctx, f.agent, first.Key.ID)
		require.NoError(t, err)
		_, _, err = f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "c"})
		require.NoError(t, err)
	})
	t.Run("unknown agent, platform tenant and duplicate name", func(t *testing.T) {
		f := newKeyFixture(t)
		_, _, err := f.svc.Create(f.ctx, uuid.New(), model.KeyInput{Name: "a"})
		require.ErrorIs(t, err, errors.ErrAgentNotFound)
		_, _, err = f.svc.Create(tenant.WithID(context.Background(), tenant.PlatformID), f.agent, model.KeyInput{Name: "a"})
		require.ErrorIs(t, err, errors.ErrAgentNotFound)
		_, _, err = f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "a"})
		require.NoError(t, err)
		_, _, err = f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "a"})
		require.ErrorIs(t, err, errors.ErrMCPKeyNameConflict)
	})
	t.Run("invalid input creates nothing", func(t *testing.T) {
		f := newKeyFixture(t)
		_, _, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: ""})
		var app *errors.AppError
		require.True(t, stderrors.As(err, &app))
		require.Equal(t, errors.CodeValidationFailed, app.Code)
		require.Empty(t, f.repo.keys)
		require.Empty(t, f.audit.events)
	})
}

func TestKeyService_RevokeIsIdempotentAndTenantScoped(t *testing.T) {
	f := newKeyFixture(t)
	created, _, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "a"})
	require.NoError(t, err)

	first, err := f.svc.Revoke(f.ctx, f.agent, created.Key.ID)
	require.NoError(t, err)
	require.Equal(t, model.KeyRevoked, first.Status)
	firstAt := *first.Key.RevokedAt

	f.now = f.now.Add(time.Hour)
	second, err := f.svc.Revoke(f.ctx, f.agent, created.Key.ID)
	require.NoError(t, err)
	require.True(t, firstAt.Equal(*second.Key.RevokedAt), "a second revoke keeps the first revocation time")
	require.Len(t, f.audit.events, 2, "created + one revoke; the repeat is not audited again")
	require.Equal(t, "mcp_key.revoked", f.audit.events[1].Action)

	other := tenant.WithID(context.Background(), "org-b")
	_, err = f.svc.Revoke(other, f.agent, created.Key.ID)
	require.ErrorIs(t, err, errors.ErrMCPKeyNotFound)
	_, err = f.svc.Update(other, f.agent, created.Key.ID, model.KeyPatch{})
	require.ErrorIs(t, err, errors.ErrMCPKeyNotFound)
	_, err = f.svc.Revoke(f.ctx, f.agent, uuid.New())
	require.ErrorIs(t, err, errors.ErrMCPKeyNotFound)
	_, err = f.svc.Revoke(f.ctx, uuid.New(), created.Key.ID)
	require.ErrorIs(t, err, errors.ErrMCPKeyNotFound, "a key is reachable only through its own Agent")
}

func TestKeyService_UpdateAuditsChangedFieldNamesOnly(t *testing.T) {
	f := newKeyFixture(t)
	created, _, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: "a"})
	require.NoError(t, err)
	name, rate := "renamed", 12
	updated, err := f.svc.Update(f.ctx, f.agent, created.Key.ID, model.KeyPatch{Name: &name, RatePerMinute: model.Optional[int]{Present: true, Value: &rate}})
	require.NoError(t, err)
	require.Equal(t, "renamed", updated.Key.Name)
	require.Equal(t, 12, *updated.Key.RatePerMinute)
	event := f.audit.events[len(f.audit.events)-1]
	require.Equal(t, "mcp_key.updated", event.Action)
	require.Equal(t, map[string]any{"agentId": f.agent.String(), "changed": []string{"name", "ratePerMinute"}}, event.Metadata)

	past := f.now.Add(-time.Minute)
	_, err = f.svc.Update(f.ctx, f.agent, created.Key.ID, model.KeyPatch{ExpiresAt: model.Optional[time.Time]{Present: true, Value: &past}})
	require.Error(t, err)
}

func TestKeyService_ListPagesNewestFirstWithUsage(t *testing.T) {
	f := newKeyFixture(t, func(c *config.MCPServerConfig) { c.MaxKeysPerAgent = 5 })
	var ids []uuid.UUID
	for _, name := range []string{"one", "two", "three"} {
		f.now = f.now.Add(time.Minute)
		view, _, err := f.svc.Create(f.ctx, f.agent, model.KeyInput{Name: name})
		require.NoError(t, err)
		ids = append(ids, view.Key.ID)
	}
	f.repo.usage[ids[2]] = model.KeyUsage{Calls: 4, SpendUSD: 0.5}

	first, err := f.svc.List(f.ctx, f.agent, pagination.Params{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []string{"three", "two"}, []string{first.Items[0].Key.Name, first.Items[1].Key.Name})
	require.NotEmpty(t, first.NextCursor)
	require.Equal(t, 4, first.Items[0].CallsToday)
	require.InDelta(t, 0.5, first.Items[0].SpendTodayUSD, 1e-9)
	require.Equal(t, time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), f.repo.usageFrom, "today is the UTC day")

	second, err := f.svc.List(f.ctx, f.agent, pagination.Params{Limit: 2, Cursor: first.NextCursor})
	require.NoError(t, err)
	require.Len(t, second.Items, 1)
	require.Equal(t, "one", second.Items[0].Key.Name)
	require.Empty(t, second.NextCursor)

	_, err = f.svc.List(f.ctx, f.agent, pagination.Params{Limit: 2, Cursor: "garbage"})
	require.Error(t, err)
	_, err = f.svc.List(f.ctx, uuid.New(), pagination.Params{Limit: 2})
	require.ErrorIs(t, err, errors.ErrAgentNotFound)
}
