package mailer

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultSentMarkerPrefix = "core:mail:"
	stateSending            = "sending"
	stateSent               = "sent"
)

// ClaimState is the answer of SentMarker.Claim.
type ClaimState int

const (
	// Claimed: the caller owns the send and must call Complete or Release.
	Claimed ClaimState = iota
	// AlreadySent: an earlier delivery of the same outbox row sent the mail.
	AlreadySent
	// InProgress: another worker is sending it right now.
	InProgress
)

// SentMarker provides claim-then-confirm idempotency per outbox row so duplicate deliveries do not re-send while
// failed sends can still retry.
type SentMarker interface {
	Claim(ctx context.Context, outboxID string, lease time.Duration) (ClaimState, error)
	Complete(ctx context.Context, outboxID string, ttl time.Duration) error
	Release(ctx context.Context, outboxID string) error
}

// RedisSentMarker is a Redis-backed SentMarker. A plain "seen" flag set before sending would drop the mail when
// delivery fails and the entry is redelivered; claiming with a short lease, confirming on success and releasing on
// failure keeps retries working while a duplicate delivery of a sent row stays a no-op.
type RedisSentMarker struct {
	client    *redis.Client
	keyPrefix string
}

// NewRedisSentMarker builds a RedisSentMarker keyed under keyPrefix (defaults to "core:mail:" when empty).
func NewRedisSentMarker(client *redis.Client, keyPrefix string) SentMarker {
	if keyPrefix == "" {
		keyPrefix = defaultSentMarkerPrefix
	}
	return &RedisSentMarker{client: client, keyPrefix: keyPrefix}
}

// Claim takes the send for outboxID for at most lease. A crash mid-send frees it after the lease.
func (m *RedisSentMarker) Claim(ctx context.Context, outboxID string, lease time.Duration) (ClaimState, error) {
	key := m.keyPrefix + outboxID
	ok, err := m.client.SetNX(ctx, key, stateSending, lease).Result()
	if err != nil {
		return Claimed, fmt.Errorf("claim mail: %w", err)
	}
	if ok {
		return Claimed, nil
	}
	state, err := m.client.Get(ctx, key).Result()
	if err != nil && !stderrors.Is(err, redis.Nil) {
		return Claimed, fmt.Errorf("read mail claim: %w", err)
	}
	if state == stateSent {
		return AlreadySent, nil
	}
	return InProgress, nil
}

// Complete records the mail as sent for ttl.
func (m *RedisSentMarker) Complete(ctx context.Context, outboxID string, ttl time.Duration) error {
	if err := m.client.Set(ctx, m.keyPrefix+outboxID, stateSent, ttl).Err(); err != nil {
		return fmt.Errorf("mark mail sent: %w", err)
	}
	return nil
}

// Release gives the claim back after a failed attempt so the redelivery can try again.
func (m *RedisSentMarker) Release(ctx context.Context, outboxID string) error {
	if err := m.client.Del(ctx, m.keyPrefix+outboxID).Err(); err != nil {
		return fmt.Errorf("release mail claim: %w", err)
	}
	return nil
}
