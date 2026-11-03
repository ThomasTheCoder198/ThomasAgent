package redislock

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// releaseTimeout bounds the unlock so a slow Redis cannot hold the caller; the lock expires on its own anyway.
const releaseTimeout = 5 * time.Second

var compareAndDelete = redis.NewScript(`if redis.call('GET', KEYS[1]) == ARGV[1] then return redis.call('DEL', KEYS[1]) else return 0 end`)

// Locker takes short-lived locks across core processes.
type Locker struct {
	client *redis.Client
}

func New(client *redis.Client) *Locker { return &Locker{client: client} }

// Lock tries once to take key for ttl. acquired is false when another holder has it. release gives the lock back only
// while this holder still owns it: a lock that timed out can already belong to someone else.
func (l *Locker) Lock(ctx context.Context, key string, ttl time.Duration) (release func(), acquired bool, err error) {
	token := uuid.NewString()
	acquired, err = l.client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		return nil, false, fmt.Errorf("take lock: %w", err)
	}
	if !acquired {
		return nil, false, nil
	}
	return func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
		defer cancel()
		_ = compareAndDelete.Run(releaseCtx, l.client, []string{key}, token).Err()
	}, true, nil
}
