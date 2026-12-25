// Package ratelimit counts fixed-window budgets in Redis. Identities (IPs, visitor ids, emails)
// are stored only as keyed HMACs.
package ratelimit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const (
	keySeparator = ":"
	// DetailRetryAfterSeconds is the RATE_LIMITED detail that says when to try again; clients and the Retry-After
	// header read it.
	DetailRetryAfterSeconds = "retryAfterSeconds"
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

// key is the Redis counter of identity under limit; a limiter or limit that could not bound anything is refused.
func (l *RedisLimiter) key(limit Limit, identity string) (string, error) {
	if len(l.hmacKey) < config.MinimumSecretLength || limit.Name == "" || limit.Max < 1 || limit.Window <= 0 {
		return "", errors.ErrInternalError
	}
	return l.keyPrefix + keySeparator + limit.Name + keySeparator + Identity(l.hmacKey, identity), nil
}

func (l *RedisLimiter) Allow(ctx context.Context, limit Limit, identity string) (Decision, error) {
	key, err := l.key(limit, identity)
	if err != nil {
		return Decision{}, err
	}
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

// Peek reports whether identity is already over limit without counting a hit: a counter above Max is refused, one at
// or below Max is allowed. A caller that counts only failures peeks first so a blocked client stays blocked.
func (l *RedisLimiter) Peek(ctx context.Context, limit Limit, identity string) (Decision, error) {
	key, err := l.key(limit, identity)
	if err != nil {
		return Decision{}, err
	}
	count, err := l.redisClient.Get(ctx, key).Int64()
	switch {
	case stderrors.Is(err, redis.Nil):
		return Decision{Allowed: true}, nil
	case err != nil:
		return Decision{}, errors.ErrInternalError.WithCause(fmt.Errorf("rate limiter %q peek: %w", limit.Name, err))
	}
	if count <= int64(limit.Max) {
		return Decision{Allowed: true}, nil
	}
	ttl, err := l.redisClient.PTTL(ctx, key).Result()
	if err != nil || ttl < 0 {
		ttl = limit.Window // the key vanished or lost its TTL between the two calls: the full window is the safe answer
	}
	return Decision{RetryAfter: ttl}, nil
}
