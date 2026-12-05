// Package loginstate keeps the single-use state of a started Google sign-in in Redis.
package loginstate

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
)

// KeyPrefix starts every sign-in state key (plan D7). The member sign-in has its own prefix so it can never read a
// Drive connection state.
const KeyPrefix = "core:login-oauth:"

// Store is the Redis side of the sign-in handshake.
type Store struct {
	redis *redis.Client
}

func NewStore(client *redis.Client) *Store { return &Store{redis: client} }

// Put stores the state for ttl; the key is the unguessable state value Google echoes back.
func (s *Store) Put(ctx context.Context, state string, entry model.LoginState, ttl time.Duration) error {
	raw, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("marshal login state: %w", err)
	}
	if err := s.redis.Set(ctx, KeyPrefix+state, raw, ttl).Err(); err != nil {
		return fmt.Errorf("store login state: %w", err)
	}
	return nil
}

// Take reads and deletes the state in one step (GETDEL), so a state works once even for two parallel callbacks.
func (s *Store) Take(ctx context.Context, state string) (model.LoginState, bool, error) {
	raw, err := s.redis.GetDel(ctx, KeyPrefix+state).Bytes()
	if stderrors.Is(err, redis.Nil) {
		return model.LoginState{}, false, nil
	}
	if err != nil {
		return model.LoginState{}, false, fmt.Errorf("take login state: %w", err)
	}
	var entry model.LoginState
	if err := json.Unmarshal(raw, &entry); err != nil {
		return model.LoginState{}, false, nil
	}
	return entry, true, nil
}
