package service

import (
	"context"

	"github.com/jackc/pgx/v5"

	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// SyncJobName is the periodic job that re-imports changed Drive files (M5 R11).
	SyncJobName = "kb-sources.sync"

	// staleSyncingBudgets is how many import timeouts a source may stay `syncing` before the sync treats it as a crashed
	// run and picks it up again.
	staleSyncingBudgets = 2

	logSyncRun  = "google kb sources synced"
	logImported = "imported"
	logFailed   = "failed"
)

// SyncService re-syncs the KB sources whose Drive file changed.
type SyncService interface {
	// SyncDue checks up to CORE_GOOGLE_SYNC_BATCH sources across orgs, oldest sync first, and returns how many it
	// imported again. A failing source never stops the others; an org whose Google access is gone is flagged once and its
	// remaining sources skipped, so a revoked grant never loops.
	SyncDue(ctx context.Context) (int64, error)
}

type SyncServiceImpl struct{ *engine }

func NewSyncService(deps SourceDeps) SyncService { return &SyncServiceImpl{engine: newEngine(deps)} }

func (s *SyncServiceImpl) SyncDue(ctx context.Context) (imported int64, err error) {
	start := s.deps.Now()
	var checked, failed int64
	defer func() {
		if s.deps.Log != nil {
			s.deps.Log.InfoContext(ctx, logSyncRun, logging.FieldCount, checked, logImported, imported, logFailed, failed,
				logging.FieldDurationMS, s.deps.Now().Sub(start).Milliseconds())
		}
	}()
	var candidates []googlemodel.SyncCandidate
	err = s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) (err error) {
		stale := s.deps.Now().Add(-staleSyncingBudgets * s.deps.Config.ImportTimeout)
		candidates, err = s.deps.Sources.Candidates(ctx, tx, stale, s.deps.Config.SyncBatch)
		return err
	})
	if err != nil {
		return 0, err
	}
	revokedTenants := map[string]bool{}
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return imported, err
		}
		if revokedTenants[candidate.TenantID] {
			s.observe(metrics.GoogleSyncAuthRequired)
			continue
		}
		checked++
		outcome, err := s.syncCandidate(ctx, candidate)
		switch {
		case outcome == metrics.GoogleSyncAuthRequired:
			revokedTenants[candidate.TenantID] = true
		case err != nil:
			failed++
		case outcome == metrics.GoogleSyncImported:
			imported++
		}
	}
	return imported, ctx.Err()
}

// syncCandidate re-reads the live row in the candidate's own tenant: the candidate list only located work.
func (s *SyncServiceImpl) syncCandidate(ctx context.Context, candidate googlemodel.SyncCandidate) (string, error) {
	scoped := tenant.WithID(ctx, candidate.TenantID)
	var source googlemodel.KBSource
	err := s.deps.Tx.WithTransaction(scoped, func(tx pgx.Tx) (err error) {
		source, err = s.deps.Sources.Get(scoped, tx, candidate.KBID, candidate.SourceID)
		return err
	})
	if err != nil {
		// Deleted since the list was read: nothing to sync.
		return metrics.GoogleSyncUnchanged, nil
	}
	return s.syncOne(scoped, source, false)
}
