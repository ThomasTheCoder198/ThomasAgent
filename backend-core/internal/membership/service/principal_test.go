package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

func set(t *testing.T, codes ...string) permission.Set {
	t.Helper()
	s, err := permission.Normalize(codes)
	require.NoError(t, err)
	return s
}

// TestDelegationTable covers spec §5.4: grant only what you hold, manage only holders of a subset, never yourself,
// and the admin is bound by nothing.
func TestDelegationTable(t *testing.T) {
	me := uuid.New()
	other := uuid.New()
	mine := set(t, "chat.use", "members.update", "agents.read")
	member := model.Principal{UserID: me, Kind: authmodel.KindMember, Permissions: mine}
	admin := model.Principal{UserID: uuid.New(), Kind: authmodel.KindPlatformAdmin}
	target := func(user uuid.UUID, codes ...string) model.Member {
		return model.Member{UserID: &user, Permissions: set(t, codes...)}
	}
	cases := []struct {
		name      string
		who       model.Principal
		grant     permission.Set
		manage    *model.Member
		forbidden bool
	}{
		{name: "member grants a subset", who: member, grant: set(t, "chat.use")},
		{name: "member grants everything they hold", who: member, grant: mine},
		{name: "member grants beyond their own", who: member, grant: set(t, "agents.update"), forbidden: true},
		{name: "member grants nothing", who: member, grant: set(t)},
		{name: "member manages a subset holder", who: member, manage: ptr(target(other, "chat.use"))},
		{name: "member manages an equal holder", who: member, manage: ptr(target(other, "chat.use", "members.update", "agents.read"))},
		{name: "member manages a superset holder", who: member, manage: ptr(target(other, "chat.use", "tools.create")), forbidden: true},
		{name: "member manages themself", who: member, manage: ptr(target(me, "chat.use")), forbidden: true},
		{name: "member manages a pending invite within their set", who: member, manage: &model.Member{Permissions: set(t, "chat.use")}},
		{name: "admin grants anything", who: admin, grant: set(t, "members.delete", "usage.read")},
		{name: "admin manages a superset holder", who: admin, manage: ptr(target(other, "members.delete"))},
		{name: "admin manages themself", who: admin, manage: ptr(target(admin.UserID, "chat.use"))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var err error
			if c.manage != nil {
				err = mayManage(c.who, *c.manage)
			} else {
				err = mayGrant(c.who, c.grant)
			}
			if c.forbidden {
				require.ErrorIs(t, err, errors.ErrForbidden)
				return
			}
			require.NoError(t, err)
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestPrincipalRequire(t *testing.T) {
	member := model.Principal{Kind: authmodel.KindMember, Permissions: set(t, "members.read")}
	require.NoError(t, requirePermission(member, permission.MembersRead))
	require.ErrorIs(t, requirePermission(member, permission.MembersCreate), errors.ErrForbidden)
	require.NoError(t, requirePermission(model.Principal{Kind: authmodel.KindPlatformAdmin}, permission.MembersDelete))
}

func TestNormalizeEmail(t *testing.T) {
	got, err := normalizeEmail("  Jane@Example.COM ")
	require.NoError(t, err)
	require.Equal(t, "jane@example.com", got)
	for _, bad := range []string{"", "plain", "a@b@c", "Name <a@b.co>", "a@b.co, c@d.co"} {
		_, err := normalizeEmail(bad)
		require.ErrorIs(t, err, errors.ErrValidationFailed, bad)
	}
}
