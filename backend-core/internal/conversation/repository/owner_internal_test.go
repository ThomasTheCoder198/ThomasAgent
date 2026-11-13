package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

func TestOwnerOf_MCPCallerOwnsByKey(t *testing.T) {
	keyID := uuid.New()
	ctx := mcpcaller.With(context.Background(), mcpcaller.Caller{KeyID: keyID, AgentID: uuid.New()})

	owner, err := ownerOf(ctx)

	require.NoError(t, err)
	require.Equal(t, keyID.String(), owner.key)
	require.Equal(t, model.ChannelMCP, owner.channel)
	require.NotNil(t, owner.mcpKeyID)
	require.Equal(t, keyID, *owner.mcpKeyID)
	require.Nil(t, owner.userID)
	require.Nil(t, owner.visitorID)
	require.Nil(t, owner.widgetID)
	require.True(t, owner.allows(model.Conversation{MCPKeyID: &keyID}))
	other := uuid.New()
	require.False(t, owner.allows(model.Conversation{MCPKeyID: &other}))
}

func TestOwnerOf_MCPCallerWinsOverVisitor(t *testing.T) {
	keyID := uuid.New()
	ctx := visitorctx.With(mcpcaller.With(context.Background(), mcpcaller.Caller{KeyID: keyID}), visitorctx.Visitor{ID: "vis_x", WidgetID: uuid.New()})

	owner, err := ownerOf(ctx)

	require.NoError(t, err)
	require.Equal(t, model.ChannelMCP, owner.channel)
}
