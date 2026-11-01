package control

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
)

const steerCap = 2

func steerUntil() time.Time { return time.Now().Add(time.Minute) }

func steered(sub Subscription) bool {
	select {
	case <-sub.Steered():
		return true
	default:
		return false
	}
}

func waitSteered(t *testing.T, sub Subscription) {
	t.Helper()
	select {
	case <-sub.Steered():
	case <-time.After(fireWait):
		t.Fatal("Steered did not fire")
	}
}

// Plan Review Focus #4: the cap is enforced in Redis, so two replicas share it.
func TestSteer_QueueCapHoldsAcrossBuses(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	runID := uuid.New()
	replicaOne, replicaTwo := NewBus(client), NewBus(client)

	require.NoError(t, replicaOne.Steer(ctx, runID, "một", steerCap, steerUntil()))
	require.NoError(t, replicaTwo.Steer(ctx, runID, "hai", steerCap, steerUntil()))
	require.ErrorIs(t, replicaOne.Steer(ctx, runID, "ba", steerCap, steerUntil()), errors.ErrSteerQueueFull)
	require.EqualValues(t, steerCap, client.LLen(ctx, steerKey(runID)).Val(), "a refused text is never queued")
}

func TestSteer_SubscriberIsWokenAndDrainsOnce(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	runID := uuid.New()
	bus := NewBus(client)
	sub, err := bus.Subscribe(ctx, runID)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Close() })
	require.False(t, steered(sub), "nothing was pushed yet")

	require.NoError(t, bus.Steer(ctx, runID, "chỉ cần bảng giá", steerCap, steerUntil()))
	require.NoError(t, bus.Steer(ctx, runID, "và bảng phí", steerCap, steerUntil()))

	waitSteered(t, sub)
	texts, err := sub.DrainSteer(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"chỉ cần bảng giá", "và bảng phí"}, texts, "oldest first")
	again, err := sub.DrainSteer(ctx)
	require.NoError(t, err)
	require.Empty(t, again)
	require.False(t, fired(sub), "a steer is not a stop")
}

// Subscribe-then-check (PW-2b6): a steer pushed while the job still waited for a worker has no listener, yet the
// subscription finds it.
func TestSteer_PushBeforeSubscribeWakesTheSubscription(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	runID := uuid.New()
	bus := NewBus(client)
	require.NoError(t, bus.Steer(ctx, runID, "đến sớm", steerCap, steerUntil()))

	sub, err := bus.Subscribe(ctx, runID)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Close() })

	require.True(t, steered(sub), "the list is checked right after the subscription is confirmed")
	texts, err := sub.DrainSteer(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"đến sớm"}, texts)
}

func TestSteer_AWakeIsPendingOnceHoweverManyTextsArrive(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	runID := uuid.New()
	bus := NewBus(client)
	sub, err := bus.Subscribe(ctx, runID)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Close() })

	require.NoError(t, bus.Steer(ctx, runID, "a", steerCap, steerUntil()))
	require.NoError(t, bus.Steer(ctx, runID, "b", steerCap, steerUntil()))
	time.Sleep(200 * time.Millisecond) // both publishes have reached the listener
	waitSteered(t, sub)
	require.False(t, steered(sub), "one token covers every text waiting")
}

func TestSteer_StopAndSteerShareOneSubscription(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	runID := uuid.New()
	bus := NewBus(client)
	sub, err := bus.Subscribe(ctx, runID)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Close() })
	require.EqualValues(t, 1, subscribers(t, client, runID), "one pubsub per run carries both signals")

	require.NoError(t, bus.Steer(ctx, runID, "x", steerCap, steerUntil()))
	waitSteered(t, sub)
	require.False(t, fired(sub))

	require.NoError(t, bus.Stop(ctx, runID, steerUntil()))
	waitFired(t, sub)
	require.False(t, steered(sub), "a stop does not look like a steer")
}

func TestSteer_TheKeyExpiresWithTheRun(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	runID := uuid.New()
	bus := NewBus(client)

	// Redis owns the absolute expiry clock; Docker and the host need not agree.
	now, err := client.Time(ctx).Result()
	require.NoError(t, err)
	until := now.Add(time.Minute)
	require.NoError(t, bus.Steer(ctx, runID, "x", steerCap, until))
	expiresAt, err := client.PExpireTime(ctx, steerKey(runID)).Result()
	require.NoError(t, err)
	require.Equal(t, until.UnixMilli(), expiresAt.Milliseconds(), "the key expires at the exact run deadline")
	texts, err := client.LRange(ctx, steerKey(runID), 0, -1).Result()
	require.NoError(t, err)
	require.Equal(t, []string{"x"}, texts, "a live run retains the steer text")

	// A run that already ended is steered with a time in the past: the text is gone at once, no error.
	ended := uuid.New()
	now, err = client.Time(ctx).Result()
	require.NoError(t, err)
	require.NoError(t, bus.Steer(ctx, ended, "late", steerCap, now.Add(-time.Second)))
	exists, err := client.Exists(ctx, steerKey(ended)).Result()
	require.NoError(t, err)
	require.Zero(t, exists)
}

func TestSteer_OneRunNeverReachesAnother(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	bus := NewBus(client)
	other, target := uuid.New(), uuid.New()
	sub, err := bus.Subscribe(ctx, other)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Close() })

	require.NoError(t, bus.Steer(ctx, target, "x", steerCap, steerUntil()))
	time.Sleep(200 * time.Millisecond)
	require.False(t, steered(sub))
	texts, err := sub.DrainSteer(ctx)
	require.NoError(t, err)
	require.Empty(t, texts)
}

func TestSteer_ASubscriptionDrainsOnlyItsOwnRun(t *testing.T) {
	client := redistest.Start(t)
	ctx := context.Background()
	bus := NewBus(client)
	mine, theirs := uuid.New(), uuid.New()
	require.NoError(t, bus.Steer(ctx, theirs, "của run khác", steerCap, steerUntil()))
	sub, err := bus.Subscribe(ctx, mine)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sub.Close() })

	texts, err := sub.DrainSteer(ctx)
	require.NoError(t, err)
	require.Empty(t, texts)
	require.EqualValues(t, 1, client.LLen(ctx, steerKey(theirs)).Val(), "the other run's text is untouched")
}
