package client

import (
	"context"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/control"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// DeletionCache resolves keys before SQL rows disappear; keys without an org segment use run/widget ids.
type IdentifierReader interface {
	CleanupIdentifiers(context.Context, postgres.DBTX) (model.DeletionIdentifiers, error)
}
type DeletionCache struct {
	db          postgres.DBTX
	identifiers IdentifierReader
	redis       *redis.Client
	scanSize    int64
	hmacKey     []byte
}

func NewDeletionCache(db postgres.DBTX, identifiers IdentifierReader, client *redis.Client, scanSize int64, hmacKey []byte) *DeletionCache {
	return &DeletionCache{db: db, identifiers: identifiers, redis: client, scanSize: scanSize, hmacKey: hmacKey}
}

func (s *DeletionCache) StopOrganization(ctx context.Context, orgID string) error {
	ids, err := s.identifiers.CleanupIdentifiers(tenant.WithID(ctx, orgID), s.db)
	if err != nil {
		return err
	}
	bus := control.NewBus(s.redis)
	for _, run := range ids.Runs {
		if run.DeadlineAt.After(time.Now()) {
			if err := bus.Stop(ctx, run.ID, run.DeadlineAt); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *DeletionCache) PurgeOrganization(ctx context.Context, orgID string) error {
	identifiers := map[string]bool{orgID: true}
	ids, err := s.identifiers.CleanupIdentifiers(tenant.WithID(ctx, orgID), s.db)
	if err != nil {
		return err
	}
	for _, id := range ids.Keys {
		identifiers[id] = true
	}
	for _, id := range ids.Visitors {
		identifiers[id] = true
		identifiers[ratelimit.Identity(s.hmacKey, id)] = true
		for _, tool := range ids.ToolNames {
			identifiers[ratelimit.Identity(s.hmacKey, id+"|"+tool)] = true
		}
	}
	return s.purgeKeys(ctx, orgID, identifiers)
}

func (s *DeletionCache) purgeKeys(ctx context.Context, orgID string, identifiers map[string]bool) error {
	var cursor uint64
	for {
		keys, next, err := s.redis.Scan(ctx, cursor, "*", s.scanSize).Result()
		if err != nil {
			return err
		}
		for _, key := range keys {
			if err := s.purgeKey(ctx, key, orgID, identifiers); err != nil {
				return err
			}
		}
		cursor = next
		if cursor == 0 {
			return nil
		}
	}
}

func (s *DeletionCache) purgeKey(ctx context.Context, key, orgID string, identifiers map[string]bool) error {
	kind, err := s.redis.Type(ctx, key).Result()
	if err != nil {
		return err
	}
	if kind == "stream" {
		if err := s.purgeStream(ctx, key, orgID); err != nil {
			return err
		}
	}
	for _, segment := range strings.FieldsFunc(key, keySeparator) {
		if identifiers[segment] {
			return s.redis.Unlink(ctx, key).Err()
		}
	}
	return nil
}

func keySeparator(r rune) bool { return r == ':' || r == '{' || r == '}' || r == '/' }

func (s *DeletionCache) purgeStream(ctx context.Context, key, orgID string) error {
	start := "-"
	for {
		entries, err := s.redis.XRangeN(ctx, key, start, "+", s.scanSize).Result()
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return nil
		}
		for _, entry := range entries {
			if entry.Values["tenant_id"] == orgID {
				if err := s.redis.XDel(ctx, key, entry.ID).Err(); err != nil {
					return err
				}
			}
		}
		start = "(" + entries[len(entries)-1].ID
	}
}
