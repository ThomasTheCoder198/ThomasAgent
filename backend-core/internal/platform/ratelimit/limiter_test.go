package ratelimit_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"

	apperrors "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
)

const (
	testPrefix  = "thomas:test:limit"
	expiryGrace = 10 * time.Second
	expiryPoll  = 50 * time.Millisecond
)

var testKey = []byte(strings.Repeat("k", config.MinimumSecretLength))

func startRedis(t *testing.T) *redis.Client {
	t.Helper()
	container, err := tcredis.Run(context.Background(), "redis:8.10.2")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
	redisURL, err := container.ConnectionString(context.Background())
	require.NoError(t, err)
	options, err := redis.ParseURL(redisURL)
	require.NoError(t, err)
	client := redis.NewClient(options)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return client
}

func TestAllowCountsWithinWindowThenBlocksWithRetryAfter(t *testing.T) {
	client := startRedis(t)
	limiter := ratelimit.NewRedisLimiter(client, testPrefix, testKey)
	limit := ratelimit.Limit{Name: "msg", Max: 2, Window: 2 * time.Second}
	ctx := context.Background()

	for range limit.Max {
		decision, err := limiter.Allow(ctx, limit, "visitor-1")
		require.NoError(t, err)
		require.True(t, decision.Allowed)
		require.Zero(t, decision.RetryAfter)
	}
	decision, err := limiter.Allow(ctx, limit, "visitor-1")
	require.NoError(t, err)
	require.False(t, decision.Allowed)
	require.Positive(t, decision.RetryAfter)
	require.LessOrEqual(t, decision.RetryAfter, limit.Window)

	// Redis owns the expiry clock (Docker VM), so wait for the key itself to disappear rather
	// than assuming a host-side sleep matches it.
	require.Eventually(t, func() bool {
		n, err := client.DBSize(ctx).Result()
		return err == nil && n == 0
	}, limit.Window+expiryGrace, expiryPoll, "the window key expires")
	decision, err = limiter.Allow(ctx, limit, "visitor-1")
	require.NoError(t, err)
	require.True(t, decision.Allowed, "a new window starts after the key expires")
}

func TestLimitsAndIdentitiesAreIndependent(t *testing.T) {
	client := startRedis(t)
	limiter := ratelimit.NewRedisLimiter(client, testPrefix, testKey)
	ctx := context.Background()
	perMinute := ratelimit.Limit{Name: "minute", Max: 1, Window: time.Minute}
	perDay := ratelimit.Limit{Name: "day", Max: 1, Window: time.Hour}

	first, err := limiter.Allow(ctx, perMinute, "a")
	require.NoError(t, err)
	require.True(t, first.Allowed)
	blocked, err := limiter.Allow(ctx, perMinute, "a")
	require.NoError(t, err)
	require.False(t, blocked.Allowed)

	other, err := limiter.Allow(ctx, perMinute, "b")
	require.NoError(t, err)
	require.True(t, other.Allowed, "another identity has its own budget")
	otherLimit, err := limiter.Allow(ctx, perDay, "a")
	require.NoError(t, err)
	require.True(t, otherLimit.Allowed, "another limit name has its own budget")
}

func TestKeysHoldOnlyAKeyedHashOfTheIdentity(t *testing.T) {
	client := startRedis(t)
	limiter := ratelimit.NewRedisLimiter(client, testPrefix, testKey)
	ctx := context.Background()
	const identity = "203.0.113.77"
	_, err := limiter.Allow(ctx, ratelimit.Limit{Name: "ip", Max: 5, Window: time.Minute}, identity)
	require.NoError(t, err)

	keys, err := client.Keys(ctx, testPrefix+":*").Result()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.NotContains(t, keys[0], identity)
	require.Equal(t, testPrefix+":ip:"+ratelimit.Identity(testKey, identity), keys[0])
	require.NotEqual(t, ratelimit.Identity(testKey, identity), ratelimit.Identity([]byte(strings.Repeat("z", config.MinimumSecretLength)), identity))
}

func TestRedisFailureReturnsTheError(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 200 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = client.Close() })
	limiter := ratelimit.NewRedisLimiter(client, testPrefix, testKey)
	_, err := limiter.Allow(context.Background(), ratelimit.Limit{Name: "x", Max: 1, Window: time.Minute}, "a")
	require.Error(t, err)
	require.ErrorIs(t, err, apperrors.ErrInternalError)
}

func TestInvalidConfigurationFailsClosed(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = client.Close() })
	short := ratelimit.NewRedisLimiter(client, testPrefix, []byte("short"))
	_, err := short.Allow(context.Background(), ratelimit.Limit{Name: "x", Max: 1, Window: time.Minute}, "a")
	require.Error(t, err)
	good := ratelimit.NewRedisLimiter(client, testPrefix, testKey)
	for _, bad := range []ratelimit.Limit{{Name: "x", Max: 0, Window: time.Minute}, {Name: "x", Max: 1}, {Max: 1, Window: time.Minute}} {
		_, err := good.Allow(context.Background(), bad, "a")
		require.Error(t, err)
	}
}

func TestPeekDoesNotCountAndRefusesOnlyOnceOver(t *testing.T) {
	client := startRedis(t)
	limiter := ratelimit.NewRedisLimiter(client, testPrefix, testKey)
	limit := ratelimit.Limit{Name: "fail", Max: 2, Window: time.Minute}
	ctx := context.Background()

	for range 5 {
		decision, err := limiter.Peek(ctx, limit, "ip")
		require.NoError(t, err)
		require.True(t, decision.Allowed, "peeking never counts")
	}
	for range limit.Max {
		_, err := limiter.Allow(ctx, limit, "ip")
		require.NoError(t, err)
	}
	decision, err := limiter.Peek(ctx, limit, "ip")
	require.NoError(t, err)
	require.True(t, decision.Allowed, "at the limit is still allowed")
	_, err = limiter.Allow(ctx, limit, "ip")
	require.NoError(t, err)
	decision, err = limiter.Peek(ctx, limit, "ip")
	require.NoError(t, err)
	require.False(t, decision.Allowed)
	require.Positive(t, decision.RetryAfter)
	other, err := limiter.Peek(ctx, limit, "other-ip")
	require.NoError(t, err)
	require.True(t, other.Allowed)
}
