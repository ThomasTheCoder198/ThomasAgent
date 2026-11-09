// Package oncegate answers "is this the first time we saw key?" across core processes, for alerts that must fire once.
package oncegate

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Gate is Redis SET NX with a TTL.
type Gate struct {
	client    *redis.Client
	keyPrefix string
}

func New(client *redis.Client, keyPrefix string) *Gate {
	return &Gate{client: client, keyPrefix: keyPrefix}
}

// First reports true for the first caller to present key within ttl and false for the rest. A Redis error is returned
// so the caller decides; it never reads as "first".
func (g *Gate) First(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	first, err := g.client.SetNX(ctx, g.keyPrefix+":"+key, 1, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("once gate: %w", err)
	}
	return first, nil
}
