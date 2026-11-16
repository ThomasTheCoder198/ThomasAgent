package mcpcaller_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
)

func TestCallerRoundTripsThroughContext(t *testing.T) {
	_, ok := mcpcaller.From(context.Background())
	require.False(t, ok)
	want := mcpcaller.Caller{KeyID: uuid.New(), AgentID: uuid.New()}
	got, ok := mcpcaller.From(mcpcaller.With(context.Background(), want))
	require.True(t, ok)
	require.Equal(t, want, got)
	_, ok = mcpcaller.From(mcpcaller.With(context.Background(), mcpcaller.Caller{AgentID: uuid.New()}))
	require.False(t, ok, "a caller without a key owns nothing")
}
