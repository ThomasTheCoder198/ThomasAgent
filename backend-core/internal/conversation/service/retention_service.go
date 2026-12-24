package service

import (
	"context"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type RetentionService interface {
	PurgeInactiveConversations(context.Context) (int64, error)
}

type RetentionServiceImpl struct {
	db   postgres.DBTX
	repo repository.ConversationRepo
	cfg  config.ConversationConfig
	now  func() time.Time
}

func NewRetentionService(db postgres.DBTX, repo repository.ConversationRepo, cfg config.ConversationConfig, now func() time.Time) RetentionService {
	return &RetentionServiceImpl{db: db, repo: repo, cfg: cfg, now: now}
}

func (s *RetentionServiceImpl) PurgeInactiveConversations(ctx context.Context) (int64, error) {
	cutoff := s.now().Add(-s.cfg.Retention)
	return purgeInBatches(ctx, s.cfg.RetentionPurgeBatch, func(ctx context.Context) (int64, error) {
		return s.repo.PurgeInactiveAcrossTenants(ctx, s.db, cutoff, s.cfg.RetentionPurgeBatch)
	})
}

// MCPRetentionService deletes the conversations of MCP keys that have been idle longer than CORE_MCP_SERVER_RETENTION.
type MCPRetentionService interface {
	PurgeInactiveMCPConversations(context.Context) (int64, error)
}

type MCPRetentionServiceImpl struct {
	db   postgres.DBTX
	repo repository.ConversationRepo
	cfg  config.MCPServerConfig
	now  func() time.Time
}

func NewMCPRetentionService(db postgres.DBTX, repo repository.ConversationRepo, cfg config.MCPServerConfig, now func() time.Time) MCPRetentionService {
	return &MCPRetentionServiceImpl{db: db, repo: repo, cfg: cfg, now: now}
}

func (s *MCPRetentionServiceImpl) PurgeInactiveMCPConversations(ctx context.Context) (int64, error) {
	cutoff := s.now().Add(-s.cfg.Retention)
	return purgeInBatches(ctx, s.cfg.PurgeBatch, func(ctx context.Context) (int64, error) {
		return s.repo.PurgeInactiveMCPAcrossTenants(ctx, s.db, cutoff, s.cfg.PurgeBatch)
	})
}

// purgeInBatches repeats purge until it deletes less than a full batch and returns the total deleted.
func purgeInBatches(ctx context.Context, batch int, purge func(context.Context) (int64, error)) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		count, err := purge(ctx)
		if err != nil {
			return total, err
		}
		total += count
		if count < int64(batch) {
			return total, nil
		}
	}
}
