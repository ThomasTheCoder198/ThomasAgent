package cache

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
)

func TestModelCacheVersionLifecycle(t *testing.T) {
	r := redistest.Start(t)
	c := NewModelCache(r)
	ctx, id, ttl := t.Context(), uuid.New(), time.Hour
	models, version, err := c.Load(ctx, id)
	require.NoError(t, err)
	require.Nil(t, models)
	require.Empty(t, version)
	rows := []model.LLMModel{{ID: uuid.New(), ProviderID: id, DisplayName: "A", Source: model.ModelSourceManual, CapabilitiesEdited: true}}
	require.NoError(t, c.Replace(ctx, id, version, rows, ttl))
	models, first, err := c.Load(ctx, id)
	require.NoError(t, err)
	require.Equal(t, rows, models)
	require.Contains(t, first, ModelKeyPrefix+id.String()+":")
	for _, key := range []string{first, providerKey(id) + currentSuffix} {
		remaining, err := r.PTTL(ctx, key).Result()
		require.NoError(t, err)
		require.InDelta(t, ttl.Milliseconds(), remaining.Milliseconds(), 2000)
	}
	require.NoError(t, c.Replace(ctx, id, first, []model.LLMModel{}, ttl))
	models, second, err := c.Load(ctx, id)
	require.NoError(t, err)
	require.NotNil(t, models)
	require.Empty(t, models)
	require.NotEqual(t, first, second)
	require.Zero(t, r.Exists(ctx, first).Val())
	tombstone, err := c.Invalidate(ctx, id, ttl)
	require.NoError(t, err)
	require.Zero(t, r.Exists(ctx, second).Val())
	// An old reader cannot resurrect its snapshot after an operator change.
	require.NoError(t, c.Replace(ctx, id, second, rows, ttl))
	models, version, err = c.Load(ctx, id)
	require.NoError(t, err)
	require.Nil(t, models)
	require.Equal(t, tombstone, version)
	require.NoError(t, c.Replace(ctx, id, tombstone, rows, ttl))
	_, current, err := c.Load(ctx, id)
	require.NoError(t, err)
	// Expire the version independently to exercise a missing snapshot under a live pointer.
	require.NoError(t, r.Del(ctx, current).Err())
	models, version, err = c.Load(ctx, id)
	require.NoError(t, err)
	require.Nil(t, models)
	require.Equal(t, current, version)
	require.NoError(t, c.Replace(ctx, id, version, rows, ttl))
	_, current, err = c.Load(ctx, id)
	require.NoError(t, err)
	// Real expiry of both keys is a miss, rather than an empty selectable catalog.
	expiringID := uuid.New()
	require.NoError(t, c.Replace(ctx, expiringID, "", rows, 20*time.Millisecond))
	require.Eventually(t, func() bool {
		expired, token, err := c.Load(ctx, expiringID)
		return err == nil && expired == nil && token == ""
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, r.Set(ctx, current, "invalid-json", ttl).Err())
	_, _, err = c.Load(ctx, id)
	require.Error(t, err)
}
