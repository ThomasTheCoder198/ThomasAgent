// Package ratelimit counts fixed-window budgets in Redis. Identities (IPs, visitor ids, emails)
// are stored only as keyed HMACs.
package ratelimit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const (
	keySeparator = ":"
	// Positions in the script's reply.
	replyLength     = 2
	replyCountIndex = 0
	replyTTLIndex   = 1
)

// countWithTTL bumps the counter and repairs one that lost its TTL, so a crash between INCR and
// PEXPIRE can never leave a permanent block. It returns the count and the remaining TTL in ms.
const countWithTTL = `
local count = redis.call('INCR', KEYS[1])
local ttl = redis.call('PTTL', KEYS[1])
if count == 1 or ttl < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  ttl = tonumber(ARGV[1])
end
return {count, ttl}
`

// Limit is one named budget: at most Max hits per Window for each identity.
type Limit struct {
	Name   string
	Max    int
	Window time.Duration
}

// Decision is the verdict for one hit; RetryAfter is set only when the hit is refused.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration
}

// Limiter is declared here for callers that only need to count hits.
type Limiter interface {
	Allow(ctx context.Context, limit Limit, identity string) (Decision, error)
}

// RedisLimiter implements Limiter. On a Redis error it returns the error and the caller decides:
// public widget routes fail closed, the login limiter rejects the login.
type RedisLimiter struct {
	redisClient *redis.Client
	script      *redis.Script
	keyPrefix   string
	hmacKey     []byte
}

func NewRedisLimiter(redisClient *redis.Client, keyPrefix string, hmacKey []byte) *RedisLimiter {
	return &RedisLimiter{
		redisClient: redisClient,
		script:      redis.NewScript(countWithTTL),
		keyPrefix:   keyPrefix,
		hmacKey:     append([]byte(nil), hmacKey...),
	}
}

// Identity is the keyed HMAC of value, hex encoded; it is safe to log and to use in a Redis key.
func Identity(hmacKey []byte, value string) string {
	mac := hmac.New(sha256.New, hmacKey)
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func (l *RedisLimiter) Allow(ctx context.Context, limit Limit, identity string) (Decision, error) {
	if len(l.hmacKey) < config.MinimumSecretLength || limit.Name == "" || limit.Max < 1 || limit.Window <= 0 {
		return Decision{}, errors.ErrInternalError
	}
	key := l.keyPrefix + keySeparator + limit.Name + keySeparator + Identity(l.hmacKey, identity)
	reply, err := l.script.Run(ctx, l.redisClient, []string{key}, max(limit.Window.Milliseconds(), 1)).Int64Slice()
	if err != nil {
		return Decision{}, errors.ErrInternalError.WithCause(fmt.Errorf("rate limiter %q increment: %w", limit.Name, err))
	}
	if len(reply) != replyLength {
		return Decision{}, errors.ErrInternalError
	}
	if reply[replyCountIndex] <= int64(limit.Max) {
		return Decision{Allowed: true}, nil
	}
	return Decision{RetryAfter: time.Duration(reply[replyTTLIndex]) * time.Millisecond}, nil
}
