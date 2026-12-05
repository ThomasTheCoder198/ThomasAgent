package convaccess_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/convaccess"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

type reader struct {
	principal membermodel.Principal
	err       error
}

func (r reader) Principal(context.Context) (membermodel.Principal, error) { return r.principal, r.err }

func member(codes ...permission.Code) reader {
	set := permission.Set{}
	for _, code := range codes {
		set[code] = struct{}{}
	}
	return reader{principal: membermodel.Principal{UserID: uuid.New(), Kind: authmodel.KindMember, Permissions: set}}
}

func TestHolds(t *testing.T) {
	ctx := context.Background()
	admin := reader{principal: membermodel.Principal{UserID: uuid.New(), Kind: authmodel.KindPlatformAdmin}}
	tests := []struct {
		name string
		ctx  context.Context
		r    convaccess.PrincipalReader
		want bool
	}{
		{"member with the code", ctx, member(permission.ConversationsRead), true},
		{"member without the code", ctx, member(permission.ChatUse), false},
		{"admin holds everything", ctx, admin, true},
		{"no reader", ctx, nil, false},
		{"reader without a principal", ctx, reader{err: errors.ErrUnauthenticated}, false},
		{"widget visitor even with a principal", visitorctx.With(ctx, visitorctx.Visitor{ID: "vis_1", WidgetID: uuid.New()}), admin, false},
		{"mcp key even with a principal", mcpcaller.With(ctx, mcpcaller.Caller{KeyID: uuid.New()}), admin, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, convaccess.Holds(tc.ctx, tc.r, permission.ConversationsRead))
		})
	}
}

func TestLacks_IsFalseWithoutAPrincipal(t *testing.T) {
	ctx := context.Background()
	require.False(t, convaccess.Lacks(ctx, nil, permission.ChatUse))
	require.False(t, convaccess.Lacks(ctx, reader{err: errors.ErrUnauthenticated}, permission.ChatUse))
	require.True(t, convaccess.Lacks(ctx, member(permission.AgentsRead), permission.ChatUse))
	require.False(t, convaccess.Lacks(ctx, member(permission.ChatUse), permission.ChatUse))
}
