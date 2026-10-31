package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

func TestResolveReturnsDecryptedKeyAndFallsBack(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	ctx := platformContext(context.Background())
	p := seedProvider(t, s)
	m, _ := s.CreateModel(ctx, model.LLMModelInput{ProviderID: p.ID, ModelRef: "x/fast", DisplayName: "Fast", Capabilities: []model.Capability{model.CapabilityChat}})
	require.NoError(t, s.AssignRole(ctx, model.RoleChatFast, m.ID))

	got, err := s.Resolve(ctx, model.RoleChatFast)
	require.NoError(t, err)
	require.Equal(t, secretKey, got.APIKey)
	require.Equal(t, "x/fast", got.ModelRef)

	got, err = s.Resolve(ctx, model.RoleDecision)
	require.NoError(t, err)
	require.Equal(t, model.RoleChatFast, got.Role)
	require.Equal(t, model.RoleDecision, got.FallbackFrom)

	_, err = s.Resolve(ctx, model.RoleChatDefault)
	require.Equal(t, errors.CodeLLMRoleNotAssigned, code(t, err))
}

// D6: the ledger and the budget count a call by the tenant that owns the provider key, which is the platform today.
func TestResolveNamesThePlatformTenantAsTheKeyOwner(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	ctx := platformContext(context.Background())
	p := seedProvider(t, s)
	m, err := s.CreateModel(ctx, model.LLMModelInput{ProviderID: p.ID, ModelRef: "x/fast", DisplayName: "Fast", Capabilities: []model.Capability{model.CapabilityChat}})
	require.NoError(t, err)
	require.NoError(t, s.AssignRole(ctx, model.RoleChatFast, m.ID))

	byRole, err := s.Resolve(ctx, model.RoleChatFast)
	require.NoError(t, err)
	byID, err := s.ResolveModel(ctx, m.ID)
	require.NoError(t, err)
	underOrg, err := s.Resolve(tenant.WithID(context.Background(), "org-a"), model.RoleChatFast)
	require.NoError(t, err)

	require.Equal(t, tenant.PlatformID, byRole.ProviderTenantID)
	require.Equal(t, tenant.PlatformID, byID.ProviderTenantID)
	require.Equal(t, tenant.PlatformID, underOrg.ProviderTenantID, "an org run still uses the platform's provider key")
}

func TestResolveDisabledProviderIsUnavailable(t *testing.T) {
	s := newTestService(t, &fakeCatalog{})
	p := seedProvider(t, s)
	m, err := s.CreateModel(platformContext(context.Background()), model.LLMModelInput{ProviderID: p.ID, ModelRef: "x", Capabilities: []model.Capability{model.CapabilityChat}})
	require.NoError(t, err)
	require.NoError(t, s.AssignRole(platformContext(context.Background()), model.RoleChatFast, m.ID))
	_, err = s.UpdateProvider(platformContext(context.Background()), p.ID, model.ProviderInput{Enabled: ptr(false)})
	require.NoError(t, err)
	_, err = s.Resolve(platformContext(context.Background()), model.RoleChatFast)
	require.Equal(t, errors.CodeProviderUnavailable, code(t, err))
}
