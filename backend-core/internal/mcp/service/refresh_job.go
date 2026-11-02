package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	MCPRefreshJobName  = "mcp-servers.refresh"
	refreshFailedField = "failed"
	refreshServerField = "server_id"
)

type RefreshCandidateReader interface {
	RefreshCandidates(context.Context, postgres.DBTX) ([]mcpmodel.RefreshCandidate, error)
}

type ServerRefresher interface {
	Refresh(context.Context, uuid.UUID) (mcpmodel.ServerDetail, error)
}

type MCPRefreshJob struct {
	candidates RefreshCandidateReader
	db         postgres.DBTX
	sync       ServerRefresher
	log        *slog.Logger
	now        func() time.Time
}

func NewMCPRefreshJob(candidates RefreshCandidateReader, db postgres.DBTX, sync ServerRefresher, log *slog.Logger, now func() time.Time) *MCPRefreshJob {
	return &MCPRefreshJob{candidates: candidates, db: db, sync: sync, log: log, now: now}
}

func (j *MCPRefreshJob) Run(ctx context.Context) (count int64, err error) {
	start := j.now()
	var failed int64
	defer func() {
		if j.log != nil {
			j.log.InfoContext(ctx, "mcp servers refreshed", logging.FieldCount, count, refreshFailedField, failed, logging.FieldDurationMS, j.now().Sub(start).Milliseconds())
		}
	}()
	items, err := j.candidates.RefreshCandidates(ctx, j.db)
	if err != nil {
		return count, err
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		orgCtx := tenant.WithID(ctx, item.TenantID)
		serverStart := j.now()
		// The sync's dialer bounds connect, and its tool client bounds the entire paginated list separately.
		if _, err := j.sync.Refresh(orgCtx, item.ServerID); err != nil {
			failed++
			if j.log != nil {
				j.log.WarnContext(orgCtx, "mcp server refresh failed", refreshServerField, item.ServerID, logging.FieldErrorCode, string(errors.CodeOf(err)), logging.FieldDurationMS, j.now().Sub(serverStart).Milliseconds())
			}
			continue
		}
		count++
	}
	return count, ctx.Err()
}
