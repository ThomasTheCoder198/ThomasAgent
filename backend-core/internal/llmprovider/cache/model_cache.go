package cache

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

const (
	ModelKeyPrefix = "core:models:"
	currentSuffix  = ":current"
	keySeparator   = ":"
	// Reading both keys in one script avoids racing a replacement that deletes the old snapshot.
	loadScript = `local current = redis.call('GET', KEYS[1]) or ''
return {current, current ~= '' and redis.call('GET', current) or ''}`
	replaceScript = `local old = redis.call('GET', KEYS[1]) or ''
if old ~= ARGV[1] then return 0 end
redis.call('SET', KEYS[2], ARGV[2], 'PX', ARGV[3])
redis.call('SET', KEYS[1], KEYS[2], 'PX', ARGV[3])
if old ~= '' then redis.call('DEL', old) end
return 1`
	// The tombstone fences off any refill that started before this invalidation.
	invalidateScript = `local old = redis.call('GET', KEYS[1])
redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2])
if old then redis.call('DEL', old) end
return ARGV[1]`
)

type ModelCache struct{ client *redis.Client }

func NewModelCache(client *redis.Client) *ModelCache { return &ModelCache{client: client} }

func providerKey(id uuid.UUID) string { return ModelKeyPrefix + id.String() }

// Load returns nil models on a miss, including an invalidation tombstone. Empty snapshots decode as [].
func (c *ModelCache) Load(ctx context.Context, id uuid.UUID) ([]model.LLMModel, string, error) {
	values, err := c.client.Eval(ctx, loadScript, []string{providerKey(id) + currentSuffix}).StringSlice()
	if err != nil {
		return nil, "", errors.ErrInternalError.WithCause(err)
	}
	version, body := values[0], values[1]
	if body == "" {
		return nil, version, nil
	}
	var models []model.LLMModel
	if err := json.Unmarshal([]byte(body), &models); err != nil {
		return nil, version, errors.ErrInternalError.WithCause(err)
	}
	if models == nil {
		return nil, version, errors.ErrInternalError
	}
	return models, version, nil
}

// Replace publishes only if no writer has changed the pointer since Load (or Invalidate).
func (c *ModelCache) Replace(ctx context.Context, id uuid.UUID, version string, models []model.LLMModel, ttl time.Duration) error {
	if ttl.Milliseconds() <= 0 {
		return errors.ErrInternalError
	}
	if models == nil {
		models = []model.LLMModel{}
	}
	body, err := json.Marshal(models)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	key := providerKey(id) + keySeparator + uuid.NewString()
	if err := c.client.Eval(ctx, replaceScript, []string{providerKey(id) + currentSuffix, key}, version, body, ttl.Milliseconds()).Err(); err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	return nil
}

func (c *ModelCache) Invalidate(ctx context.Context, id uuid.UUID, ttl time.Duration) (string, error) {
	if ttl.Milliseconds() <= 0 {
		return "", errors.ErrInternalError
	}
	version := providerKey(id) + keySeparator + uuid.NewString()
	if err := c.client.Eval(ctx, invalidateScript, []string{providerKey(id) + currentSuffix}, version, ttl.Milliseconds()).Err(); err != nil {
		return "", errors.ErrInternalError.WithCause(err)
	}
	return version, nil
}
