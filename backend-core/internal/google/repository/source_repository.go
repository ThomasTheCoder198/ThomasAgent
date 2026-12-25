package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/orgsql"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const sourceColumns = `tenant_id, id, kb_id, kind, drive_file_id, name, file_id, status, error_code, modified_time, last_synced_at, created_at`

// SourceRepo stores the KB sources. Every method is scoped by the tenant in ctx except Candidates, the system-level read
// that locates work for the periodic sync.
type SourceRepo interface {
	// Insert answers KB_SOURCE_CONFLICT when the Drive file is already linked to the KB.
	Insert(ctx context.Context, db postgres.DBTX, source googlemodel.KBSource) error
	// Get answers KB_SOURCE_NOT_FOUND for a source that is missing or belongs to another KB.
	Get(ctx context.Context, db postgres.DBTX, kbID, id uuid.UUID) (googlemodel.KBSource, error)
	List(ctx context.Context, db postgres.DBTX, kbID uuid.UUID, params pagination.Params) (pagination.Page[googlemodel.KBSource], error)
	// Update writes the sync outcome of a source: name, file, status, error, modified time and last sync.
	Update(ctx context.Context, db postgres.DBTX, source googlemodel.KBSource) error
	Delete(ctx context.Context, db postgres.DBTX, kbID, id uuid.UUID) error
	// MarkAuthRequired flags every source of the tenant whose Google access is gone; it returns how many changed.
	MarkAuthRequired(ctx context.Context, db postgres.DBTX) (int64, error)
	// ResetAuthRequired puts the flagged sources back to ready after a reconnect: their last import is still good and the
	// next sync compares modifiedTime.
	ResetAuthRequired(ctx context.Context, db postgres.DBTX) (int64, error)
	// Candidates lists up to limit sources that may need a sync, across tenants: ready and failed ones, and syncing ones
	// that began before staleBefore (a crashed run). Sources waiting for a reconnect and deleting orgs are skipped.
	Candidates(ctx context.Context, db postgres.DBTX, staleBefore time.Time, limit int) ([]googlemodel.SyncCandidate, error)
}

type sourceRepo struct{}

func NewSourceRepo() SourceRepo { return sourceRepo{} }

func scanSource(row pgx.Row) (googlemodel.KBSource, error) {
	var s googlemodel.KBSource
	err := row.Scan(&s.TenantID, &s.ID, &s.KBID, &s.Kind, &s.DriveFileID, &s.Name, &s.FileID, &s.Status, &s.ErrorCode, &s.ModifiedTime, &s.LastSyncedAt, &s.CreatedAt)
	if err != nil {
		return googlemodel.KBSource{}, err
	}
	return s, nil
}

func (sourceRepo) Insert(ctx context.Context, db postgres.DBTX, s googlemodel.KBSource) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO kb_sources (id, tenant_id, kb_id, kind, drive_file_id, name, file_id, status, error_code, modified_time, last_synced_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		s.ID, tenantID, s.KBID, s.Kind, s.DriveFileID, s.Name, s.FileID, s.Status, s.ErrorCode, s.ModifiedTime, s.LastSyncedAt, s.CreatedAt)
	switch {
	case postgres.IsUniqueViolation(err):
		return errors.ErrKbSourceConflict
	case err != nil:
		return fmt.Errorf("insert kb source: %w", err)
	}
	return nil
}

func (sourceRepo) Get(ctx context.Context, db postgres.DBTX, kbID, id uuid.UUID) (googlemodel.KBSource, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return googlemodel.KBSource{}, err
	}
	source, err := scanSource(db.QueryRow(ctx, `SELECT `+sourceColumns+` FROM kb_sources WHERE tenant_id = $1 AND kb_id = $2 AND id = $3`, tenantID, kbID, id))
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return googlemodel.KBSource{}, errors.ErrKbSourceNotFound
	case err != nil:
		return googlemodel.KBSource{}, fmt.Errorf("get kb source: %w", err)
	}
	return source, nil
}

func (sourceRepo) List(ctx context.Context, db postgres.DBTX, kbID uuid.UUID, params pagination.Params) (pagination.Page[googlemodel.KBSource], error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return pagination.Page[googlemodel.KBSource]{}, err
	}
	query := `SELECT ` + sourceColumns + ` FROM kb_sources WHERE tenant_id = $1 AND kb_id = $2`
	args := []any{tenantID, kbID}
	if params.Cursor != "" {
		at, id, err := pagination.DecodeTimeID(params.Cursor)
		if err != nil {
			return pagination.Page[googlemodel.KBSource]{}, err
		}
		query += ` AND (created_at, id) < ($3, $4::uuid)`
		args = append(args, at, id)
	}
	query += fmt.Sprintf(` ORDER BY created_at DESC, id DESC LIMIT %d`, params.Fetch())
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return pagination.Page[googlemodel.KBSource]{}, fmt.Errorf("list kb sources: %w", err)
	}
	defer rows.Close()
	items := []googlemodel.KBSource{}
	for rows.Next() {
		source, err := scanSource(rows)
		if err != nil {
			return pagination.Page[googlemodel.KBSource]{}, fmt.Errorf("scan kb source: %w", err)
		}
		items = append(items, source)
	}
	if err := rows.Err(); err != nil {
		return pagination.Page[googlemodel.KBSource]{}, fmt.Errorf("list kb sources: %w", err)
	}
	return pagination.Trim(items, params, func(s googlemodel.KBSource) string { return pagination.EncodeTime(s.CreatedAt, s.ID.String()) }), nil
}

func (sourceRepo) Update(ctx context.Context, db postgres.DBTX, s googlemodel.KBSource) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	command, err := db.Exec(ctx, `UPDATE kb_sources SET name = $3, file_id = $4, status = $5, error_code = $6, modified_time = $7, last_synced_at = $8
		WHERE tenant_id = $1 AND id = $2`, tenantID, s.ID, s.Name, s.FileID, s.Status, s.ErrorCode, s.ModifiedTime, s.LastSyncedAt)
	if err != nil {
		return fmt.Errorf("update kb source: %w", err)
	}
	if command.RowsAffected() == 0 {
		return errors.ErrKbSourceNotFound
	}
	return nil
}

func (sourceRepo) Delete(ctx context.Context, db postgres.DBTX, kbID, id uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	command, err := db.Exec(ctx, `DELETE FROM kb_sources WHERE tenant_id = $1 AND kb_id = $2 AND id = $3`, tenantID, kbID, id)
	if err != nil {
		return fmt.Errorf("delete kb source: %w", err)
	}
	if command.RowsAffected() == 0 {
		return errors.ErrKbSourceNotFound
	}
	return nil
}

func (sourceRepo) MarkAuthRequired(ctx context.Context, db postgres.DBTX) (int64, error) {
	return setTenantStatus(ctx, db, `UPDATE kb_sources SET status = $2, error_code = $3 WHERE tenant_id = $1 AND status <> $2`,
		googlemodel.SourceAuthRequired, string(errors.CodeGoogleAuthRequired))
}

func (sourceRepo) ResetAuthRequired(ctx context.Context, db postgres.DBTX) (int64, error) {
	return setTenantStatus(ctx, db, `UPDATE kb_sources SET status = $2, error_code = NULL WHERE tenant_id = $1 AND status = $3`,
		googlemodel.SourceReady, googlemodel.SourceAuthRequired)
}

func setTenantStatus(ctx context.Context, db postgres.DBTX, query string, args ...any) (int64, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return 0, err
	}
	command, err := db.Exec(ctx, query, append([]any{tenantID}, args...)...)
	if err != nil {
		return 0, fmt.Errorf("update kb source status: %w", err)
	}
	return command.RowsAffected(), nil
}

func (sourceRepo) Candidates(ctx context.Context, db postgres.DBTX, staleBefore time.Time, limit int) ([]googlemodel.SyncCandidate, error) {
	// This system-level read only locates work; each sync re-reads the live row in its own tenant context. Oldest sync
	// first, so a batch limit rotates through every source instead of starving the newest ones.
	rows, err := db.Query(ctx, `SELECT s.tenant_id, s.kb_id, s.id FROM kb_sources s
		WHERE (s.status IN ($1, $2) OR (s.status = $3 AND COALESCE(s.last_synced_at, s.created_at) < $4))
		AND EXISTS (SELECT 1 FROM organizations o WHERE o.id = s.tenant_id AND `+orgsql.Live+`)
		ORDER BY COALESCE(s.last_synced_at, s.created_at), s.id LIMIT $5`,
		googlemodel.SourceReady, googlemodel.SourceFailed, googlemodel.SourceSyncing, staleBefore, limit)
	if err != nil {
		return nil, fmt.Errorf("list kb source candidates: %w", err)
	}
	defer rows.Close()
	items := []googlemodel.SyncCandidate{}
	for rows.Next() {
		var item googlemodel.SyncCandidate
		if err := rows.Scan(&item.TenantID, &item.KBID, &item.SourceID); err != nil {
			return nil, fmt.Errorf("scan kb source candidate: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate kb source candidates: %w", err)
	}
	return items, nil
}
