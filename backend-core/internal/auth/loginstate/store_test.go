package loginstate

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
)

func TestStore_TakeIsSingleUseAndExpires(t *testing.T) {
	client := redistest.Start(t)
	store := NewStore(client)
	ctx := context.Background()
	entry := model.LoginState{Verifier: "verifier", Nonce: "nonce"}
	require.NoError(t, store.Put(ctx, "state-1", entry, time.Minute))
	require.Positive(t, client.TTL(ctx, KeyPrefix+"state-1").Val())

	got, found, err := store.Take(ctx, "state-1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, entry, got)
	_, found, err = store.Take(ctx, "state-1")
	require.NoError(t, err)
	require.False(t, found, "a state works once")

	require.NoError(t, store.Put(ctx, "state-2", entry, 50*time.Millisecond))
	time.Sleep(120 * time.Millisecond)
	_, found, err = store.Take(ctx, "state-2")
	require.NoError(t, err)
	require.False(t, found, "an expired state is gone")
}

func TestStore_CorruptEntryIsNotFound(t *testing.T) {
	client := redistest.Start(t)
	require.NoError(t, client.Set(context.Background(), KeyPrefix+"bad", "not json", time.Minute).Err())
	_, found, err := NewStore(client).Take(context.Background(), "bad")
	require.NoError(t, err)
	require.False(t, found)
}
