package model

import (
	"testing"

	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

func TestPrincipal_CanAndCanAny(t *testing.T) {
	set, err := permission.Normalize([]string{string(permission.ChatUse)})
	require.NoError(t, err)
	member := Principal{Kind: authmodel.KindMember, Permissions: set}
	require.True(t, member.Can(permission.ChatUse))
	require.True(t, member.Can(permission.AgentsRead), "chat.use brings agents.read")
	require.False(t, member.Can(permission.AgentsCreate))
	require.True(t, member.CanAny(permission.AgentsCreate, permission.ChatUse))
	require.False(t, member.CanAny(permission.AgentsCreate, permission.MembersRead))
	require.False(t, member.CanAny())

	admin := Principal{Kind: authmodel.KindPlatformAdmin}
	require.True(t, admin.Can(permission.MembersDelete))
	require.False(t, Principal{}.Can(permission.ChatUse), "no kind is no access")
}
