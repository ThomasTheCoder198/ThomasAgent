package actor

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFromContext_ReturnsTheActorOnlyWhenOneWasSet(t *testing.T) {
	_, ok := FromContext(context.Background())
	require.False(t, ok)
	_, ok = FromContext(WithActor(context.Background(), ""))
	require.False(t, ok, "an empty actor is no actor")
	got, ok := FromContext(WithActor(context.Background(), UserPrefix+"u1"))
	require.True(t, ok)
	require.Equal(t, "user:u1", got)
}
