package oncegate

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
)

func TestFirstIsTrueOnceThenFalseUntilTheTTLEnds(t *testing.T) {
	ctx := context.Background()
	gate := New(redistest.Start(t), "test")
	first, err := gate.First(ctx, "k", time.Second)
	require.NoError(t, err)
	require.True(t, first)
	again, err := gate.First(ctx, "k", time.Second)
	require.NoError(t, err)
	require.False(t, again)
	other, err := gate.First(ctx, "k2", time.Second)
	require.NoError(t, err)
	require.True(t, other)
	require.Eventually(t, func() bool { ok, _ := gate.First(ctx, "k", time.Second); return ok }, 3*time.Second, 100*time.Millisecond)
}
