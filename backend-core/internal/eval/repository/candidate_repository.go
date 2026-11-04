package repository

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const candidateColumns = `id, tenant_id, user_id, run_id, conversation_id, question, history, answer, sources, label, note, created_at`

// CandidateRepo stores eval candidates. The tenant is always the one in ctx (rule 11); the user is an explicit
// argument because a candidate belongs to the user who added it.
type CandidateRepo interface {
	// Insert is idempotent on (tenant_id, user_id, run_id): it returns the stored row, new or existing, and whether it was new.
	Insert(ctx context.Context, db postgres.DBTX, c model.Candidate) (stored model.Candidate, created bool, err error)
	// List returns at most limit+1 rows, newest first, so the caller can tell whether a next page exists.
	List(ctx context.Context, db postgres.DBTX, userID uuid.UUID, limit int, cursor *model.CandidateCursor) ([]model.Candidate, error)
	// ListForExport returns every candidate of the tenant in ctx, whoever added it, oldest first: the operator's
	// `core eval export-candidates` reads the whole org, the routes only ever the caller's own.
	ListForExport(ctx context.Context, db postgres.DBTX) ([]model.Candidate, error)
	// Delete reports whether a row of this tenant and user was removed.
	Delete(ctx context.Context, db postgres.DBTX, userID, id uuid.UUID) (bool, error)
}

type candidateRepo struct{}

func NewCandidateRepo() CandidateRepo { return candidateRepo{} }

func (candidateRepo) Insert(ctx context.Context, db postgres.DBTX, c model.Candidate) (model.Candidate, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Candidate{}, false, err
	}
	history, err := json.Marshal(nonNil(c.History))
	if err != nil {
		return model.Candidate{}, false, fmt.Errorf("encode candidate history: %w", err)
	}
	sources, err := json.Marshal(nonNil(c.Sources))
	if err != nil {
		return model.Candidate{}, false, fmt.Errorf("encode candidate sources: %w", err)
	}
	stored, err := scanCandidate(db.QueryRow(ctx, `INSERT INTO eval_candidates
		(id, tenant_id, user_id, run_id, conversation_id, question, history, answer, sources, label, note, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (tenant_id, user_id, run_id) DO NOTHING RETURNING `+candidateColumns,
		c.ID, tenantID, c.UserID, c.RunID, c.ConversationID, c.Question, history, c.Answer, sources, c.Label, c.Note, c.CreatedAt))
	if err == nil {
		return stored, true, nil
	}
	if !stderrors.Is(err, pgx.ErrNoRows) {
		return model.Candidate{}, false, fmt.Errorf("insert eval candidate: %w", err)
	}
	existing, err := scanCandidate(db.QueryRow(ctx, `SELECT `+candidateColumns+` FROM eval_candidates
		WHERE tenant_id = $1 AND user_id = $2 AND run_id = $3`, tenantID, c.UserID, c.RunID))
	if err != nil {
		return model.Candidate{}, false, fmt.Errorf("read existing eval candidate: %w", err)
	}
	return existing, false, nil
}

// List reads exactly limit rows; the service asks for pagination.Params.Fetch().
func (candidateRepo) List(ctx context.Context, db postgres.DBTX, userID uuid.UUID, limit int, cursor *model.CandidateCursor) ([]model.Candidate, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var afterAt any
	var afterID uuid.UUID
	if cursor != nil {
		afterAt, afterID = cursor.CreatedAt, cursor.ID
	}
	rows, err := db.Query(ctx, `SELECT `+candidateColumns+` FROM eval_candidates
		WHERE tenant_id = $1 AND user_id = $2 AND ($3::timestamptz IS NULL OR (created_at, id) < ($3, $4))
		ORDER BY created_at DESC, id DESC LIMIT $5`, tenantID, userID, afterAt, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list eval candidates: %w", err)
	}
	defer rows.Close()
	list := []model.Candidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan eval candidate: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list eval candidates: %w", err)
	}
	return list, nil
}

func (candidateRepo) ListForExport(ctx context.Context, db postgres.DBTX) ([]model.Candidate, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+candidateColumns+` FROM eval_candidates WHERE tenant_id = $1 ORDER BY created_at, id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("export eval candidates: %w", err)
	}
	defer rows.Close()
	list := []model.Candidate{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan eval candidate: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("export eval candidates: %w", err)
	}
	return list, nil
}

func (candidateRepo) Delete(ctx context.Context, db postgres.DBTX, userID, id uuid.UUID) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `DELETE FROM eval_candidates WHERE id = $1 AND tenant_id = $2 AND user_id = $3`, id, tenantID, userID)
	if err != nil {
		return false, fmt.Errorf("delete eval candidate: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

// nonNil keeps an empty list as [] in jsonb, never null (the columns are NOT NULL DEFAULT '[]').
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func scanCandidate(row pgx.Row) (model.Candidate, error) {
	var c model.Candidate
	var history, sources []byte
	if err := row.Scan(&c.ID, &c.TenantID, &c.UserID, &c.RunID, &c.ConversationID, &c.Question, &history, &c.Answer, &sources,
		&c.Label, &c.Note, &c.CreatedAt); err != nil {
		return model.Candidate{}, err
	}
	if err := json.Unmarshal(history, &c.History); err != nil {
		return model.Candidate{}, fmt.Errorf("decode candidate history: %w", err)
	}
	if err := json.Unmarshal(sources, &c.Sources); err != nil {
		return model.Candidate{}, fmt.Errorf("decode candidate sources: %w", err)
	}
	return c, nil
}
