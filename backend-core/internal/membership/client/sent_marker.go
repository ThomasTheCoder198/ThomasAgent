// Package client holds the membership domain's calls to outside systems: here, the Redis keys that make the
// invitation email job idempotent.
package client

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	sentMarkerPrefix = "core:invite-email:"
	stateSending     = "sending"
	stateSent        = "sent"
)

// ClaimState is the answer of Claim.
type ClaimState int

const (
	// Claimed: the caller owns the send and must call Complete or Release.
	Claimed ClaimState = iota
	// AlreadySent: an earlier delivery of the same outbox row sent the mail.
	AlreadySent
	// InProgress: another worker is sending it right now.
	InProgress
)

// SentMarker is a claim-then-confirm key per outbox row. A plain "seen" flag set before sending would drop the mail
// when the SMTP call fails and the entry is redelivered; claiming with a short lease, confirming on success and
// releasing on failure keeps retries working while a duplicate delivery of a sent row stays a no-op.
type SentMarker struct {
	client *redis.Client
}

// NewSentMarker works on the worker's Redis client.
func NewSentMarker(client *redis.Client) *SentMarker { return &SentMarker{client: client} }

// Claim takes the send for outboxID for at most lease. A crash mid-send frees it after the lease.
func (m *SentMarker) Claim(ctx context.Context, outboxID string, lease time.Duration) (ClaimState, error) {
	key := sentMarkerPrefix + outboxID
	ok, err := m.client.SetNX(ctx, key, stateSending, lease).Result()
	if err != nil {
		return Claimed, fmt.Errorf("claim invite email: %w", err)
	}
	if ok {
		return Claimed, nil
	}
	state, err := m.client.Get(ctx, key).Result()
	if err != nil && !stderrors.Is(err, redis.Nil) {
		return Claimed, fmt.Errorf("read invite email claim: %w", err)
	}
	if state == stateSent {
		return AlreadySent, nil
	}
	return InProgress, nil
}

// Complete records the mail as sent for ttl.
func (m *SentMarker) Complete(ctx context.Context, outboxID string, ttl time.Duration) error {
	if err := m.client.Set(ctx, sentMarkerPrefix+outboxID, stateSent, ttl).Err(); err != nil {
		return fmt.Errorf("mark invite email sent: %w", err)
	}
	return nil
}

// Release gives the claim back after a failed attempt so the redelivery can try again.
func (m *SentMarker) Release(ctx context.Context, outboxID string) error {
	if err := m.client.Del(ctx, sentMarkerPrefix+outboxID).Err(); err != nil {
		return fmt.Errorf("release invite email claim: %w", err)
	}
	return nil
}
