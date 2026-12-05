package repository

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const ownerEmail = "thomas@example.com"

func TestUserRepo_RejectsMissingTenant(t *testing.T) {
	users := NewUserRepo(pgtest.Start(t))
	_, err := users.CountAdmins(t.Context())
	require.ErrorIs(t, err, errors.ErrMissingTenant, "absent tenant must never select the platform")
	_, err = users.CreateUser(t.Context(), ownerEmail, "hash")
	require.ErrorIs(t, err, errors.ErrMissingTenant)
	_, _, err = users.FindUserByEmail(t.Context(), ownerEmail)
	require.ErrorIs(t, err, errors.ErrMissingTenant)
}

func TestUserRepo_UsesTrustedTenantContext(t *testing.T) {
	pool := pgtest.Start(t)
	users := NewUserRepo(pool)
	platform, err := users.CreateUser(tenant.WithID(t.Context(), tenant.PlatformID), ownerEmail, "platform-hash")
	require.NoError(t, err)
	otherCtx := tenant.WithID(t.Context(), "other")
	other, err := users.CreateUser(otherCtx, ownerEmail, "other-hash")
	require.NoError(t, err)
	require.NotEqual(t, platform.ID, other.ID)
	got, hash, err := users.FindUserByEmail(otherCtx, ownerEmail)
	require.NoError(t, err)
	require.Equal(t, other.ID, got.ID)
	require.Equal(t, "other-hash", hash)
	_, err = pool.Exec(t.Context(), `INSERT INTO users (tenant_id,email,password_hash, kind) VALUES ('other','second@example.com','hash', 'platform_admin')`)
	require.NoError(t, err)
	count, err := users.CountAdmins(otherCtx)
	require.NoError(t, err)
	require.Equal(t, 2, count)
}

func TestUserRepo_FindUserByEmailScopesSameEmailByTenant(t *testing.T) {
	pool := pgtest.Start(t)
	users := NewUserRepo(pool)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	platform, err := users.CreateUser(ctx, ownerEmail, "platform-hash")
	require.NoError(t, err)
	otherID := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO users (id, tenant_id, email, password_hash, kind) VALUES ($1, $2, $3, $4, 'platform_admin')`, otherID, "other", ownerEmail, "other-hash")
	require.NoError(t, err)
	user, _, err := users.FindUserByEmail(ctx, ownerEmail)
	require.NoError(t, err)
	require.Equal(t, platform.ID, user.ID)
	count, err := users.CountAdmins(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestUserRepo_CreateUserIsPlatformAdminAndMembersDoNotCount(t *testing.T) {
	pool := pgtest.Start(t)
	users := NewUserRepo(pool)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	admin, err := users.CreateUser(ctx, ownerEmail, "hash")
	require.NoError(t, err)
	require.Equal(t, model.KindPlatformAdmin, admin.Kind)
	member, err := users.InsertMember(ctx, "member@example.com", "Member", "")
	require.NoError(t, err)
	require.Equal(t, model.KindMember, member.Kind)
	require.Nil(t, member.GoogleSub)

	admins, err := users.CountAdmins(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, admins)
	got, hash, err := users.FindUserByEmail(ctx, "member@example.com")
	require.NoError(t, err)
	require.Equal(t, model.KindMember, got.Kind)
	require.Empty(t, hash, "a member has no password hash")
}

func TestUserRepo_InsertMemberConflictsOnEmailAndGoogleSub(t *testing.T) {
	users := NewUserRepo(pgtest.Start(t))
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	first, err := users.InsertMember(ctx, "a@example.com", "A", "sub-1")
	require.NoError(t, err)
	require.NotNil(t, first.GoogleSub)
	_, err = users.InsertMember(ctx, "a@example.com", "A", "sub-2")
	require.ErrorIs(t, err, errors.ErrConflict, "same email")
	_, err = users.InsertMember(ctx, "b@example.com", "B", "sub-1")
	require.ErrorIs(t, err, errors.ErrConflict, "same google_sub")
	_, err = users.InsertMember(ctx, "c@example.com", "C", "")
	require.NoError(t, err)
	_, err = users.InsertMember(ctx, "d@example.com", "D", "")
	require.NoError(t, err, "unbound members share the NULL sub")
}

func TestUserRepo_FindUserByGoogleSubAcrossTenants(t *testing.T) {
	users := NewUserRepo(pgtest.Start(t))
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	member, err := users.InsertMember(ctx, "a@example.com", "A", "sub-1")
	require.NoError(t, err)

	got, found, err := users.FindUserByGoogleSubAcrossTenants(t.Context(), "sub-1")
	require.NoError(t, err, "no tenant in ctx: the verified sub selects the user")
	require.True(t, found)
	require.Equal(t, member.ID, got.ID)
	require.Equal(t, model.KindMember, got.Kind)
	_, found, err = users.FindUserByGoogleSubAcrossTenants(t.Context(), "unknown")
	require.NoError(t, err)
	require.False(t, found)
}

func TestUserRepo_BindGoogleSubOnlyForAnUnboundMember(t *testing.T) {
	pool := pgtest.Start(t)
	users := NewUserRepo(pool)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	admin, err := users.CreateUser(ctx, ownerEmail, "hash")
	require.NoError(t, err)
	first, err := users.InsertMember(ctx, "first@example.test", "First", "")
	require.NoError(t, err)
	second, err := users.InsertMember(ctx, "second@example.test", "Second", "")
	require.NoError(t, err)

	require.NoError(t, users.BindGoogleSub(ctx, first.ID, "sub-1"))
	got, found, err := users.FindUserByGoogleSubAcrossTenants(ctx, "sub-1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, first.ID, got.ID)

	require.ErrorIs(t, users.BindGoogleSub(ctx, first.ID, "sub-other"), errors.ErrConflict, "an already bound member keeps their account")
	require.ErrorIs(t, users.BindGoogleSub(ctx, second.ID, "sub-1"), errors.ErrConflict, "a sub belongs to one user")
	require.ErrorIs(t, users.BindGoogleSub(ctx, admin.ID, "sub-admin"), errors.ErrConflict, "the admin never binds a Google account")
	require.ErrorIs(t, users.BindGoogleSub(tenant.WithID(t.Context(), "other"), second.ID, "sub-2"), errors.ErrConflict, "another tenant's context finds no such user")
	_, _, err = NewUserRepo(pool).FindUserByEmail(t.Context(), ownerEmail)
	require.ErrorIs(t, err, errors.ErrMissingTenant)
}
