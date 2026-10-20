package control

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	steerKeyPrefix = "steer:"
	// steerMessage is what a push publishes on the control channel; stopMessage tells the listener apart.
	steerMessage = "steer"
	// steerFull is the push script's answer when the list already holds the cap.
	steerFull = -1
)

func steerKey(runID uuid.UUID) string { return steerKeyPrefix + runID.String() }

// steerPushScript appends unless the list already holds the cap, and keeps the key no longer than the run can live. The
// cap is checked in Redis, so two API replicas share it.
var steerPushScript = redis.NewScript(`
local n = redis.call('LLEN', KEYS[1])
if n >= tonumber(ARGV[1]) then return -1 end
redis.call('RPUSH', KEYS[1], ARGV[2])
redis.call('PEXPIREAT', KEYS[1], ARGV[3])
return n + 1`)

// steerDrainScript takes every text at once, so two drains never both read the same text.
var steerDrainScript = redis.NewScript(`
local items = redis.call('LRANGE', KEYS[1], 0, -1)
redis.call('DEL', KEYS[1])
return items`)

// Steer queues a steer text for a running run and wakes it (R17): a capped list per run holds the texts, the publish on
// the control channel tells the run to drain. `until` is when the run can no longer use the text (deadline_at + finish
// timeout); a time in the past is accepted and the text is gone at once. ErrSteerQueueFull when `maxPending` texts wait.
// Tenant isolation is the caller's: the service proves the run is the caller's before it pushes (rule 11).
func (b *Bus) Steer(ctx context.Context, runID uuid.UUID, text string, maxPending int, until time.Time) error {
	queued, err := steerPushScript.Run(ctx, b.redis, []string{steerKey(runID)}, maxPending, text, until.UnixMilli()).Int()
	if err != nil {
		return errors.ToAppError(fmt.Errorf("push steer: %w", err))
	}
	if queued == steerFull {
		return errors.ErrSteerQueueFull
	}
	if err := b.redis.Publish(ctx, channelKey(runID), steerMessage).Err(); err != nil {
		return errors.ToAppError(fmt.Errorf("publish steer: %w", err))
	}
	return nil
}

// wakeIfSteerWaiting is the "check" half of subscribe-then-check for steer: a text pushed while the job still waited for
// a worker has no listener to wake. When Redis cannot answer it wakes anyway; the drain then reports the failure.
func (s *subscription) wakeIfSteerWaiting(ctx context.Context) {
	waiting, err := s.bus.redis.LLen(ctx, steerKey(s.runID)).Result()
	if err != nil || waiting > 0 {
		s.wake()
	}
}

func (s *subscription) wake() {
	select {
	case s.steered <- struct{}{}:
	default: // a wake is already pending
	}
}

func (s *subscription) Steered() <-chan struct{} { return s.steered }

func (s *subscription) DrainSteer(ctx context.Context) ([]string, error) {
	texts, err := steerDrainScript.Run(ctx, s.bus.redis, []string{steerKey(s.runID)}).StringSlice()
	if err != nil {
		return nil, errors.ToAppError(fmt.Errorf("drain steer: %w", err))
	}
	return texts, nil
}
