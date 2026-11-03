package redislock_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redislock"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
)

const (
	lockKey = "lock:test:one"
	lockTTL = time.Minute
)

func TestLock_OnlyOneHolderAtATimeAndReleaseFreesIt(t *testing.T) {
	locker := redislock.New(redistest.Start(t))
	release, acquired, err := locker.Lock(t.Context(), lockKey, lockTTL)
	require.NoError(t, err)
	require.True(t, acquired)

	_, second, err := locker.Lock(t.Context(), lockKey, lockTTL)
	require.NoError(t, err)
	require.False(t, second, "the key is held")

	release()
	release, again, err := locker.Lock(t.Context(), lockKey, lockTTL)
	require.NoError(t, err)
	require.True(t, again)
	release()
}

func TestLock_ALateReleaseDoesNotDeleteTheNewHoldersLock(t *testing.T) {
	client := redistest.Start(t)
	locker := redislock.New(client)
	staleRelease, acquired, err := locker.Lock(t.Context(), lockKey, lockTTL)
	require.NoError(t, err)
	require.True(t, acquired)

	require.NoError(t, client.Del(t.Context(), lockKey).Err()) // the first lock timed out
	release, acquired, err := locker.Lock(t.Context(), lockKey, lockTTL)
	require.NoError(t, err)
	require.True(t, acquired)

	staleRelease()
	_, third, err := locker.Lock(t.Context(), lockKey, lockTTL)
	require.NoError(t, err)
	require.False(t, third, "the stale release left the new holder's lock alone")
	release()
}
