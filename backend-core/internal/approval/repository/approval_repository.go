// Package repository stores approvals: SQL only. Every query filters tenant_id from ctx except ExpiryCandidates, the
// sweep's cross-tenant read.
package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const approvalColumns = `a.id, a.run_id, a.conversation_id, a.tool_call_id, a.tool_name, a.tool_id, a.input_sha256, a.status, a.always,
	a.decided_by, a.decided_at, a.expires_at, a.created_at`

// ApprovalRepo is the approvals table. The close methods only ever touch status='pending' rows, so a row another path
// closed is never rewritten, and they return exactly the rows they changed: callers close parts and audit for those.
type ApprovalRepo interface {
	// InsertAll writes the rows as given (a row may already be closed: a call a cap or a Stop cut off is stored cancelled).
	InsertAll(ctx context.Context, db postgres.DBTX, approvals []approvalmodel.Approval) error
	// ForRun lists the run's approvals, oldest first.
	ForRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]approvalmodel.Approval, error)
	// ConsumeAll records the owner's decisions on the run's pending, unexpired approvals; a decision whose approval id
	// does not belong to its tool call changes nothing. It returns the rows it changed.
	ConsumeAll(ctx context.Context, db postgres.DBTX, runID uuid.UUID, decisions []approvalmodel.Decision, userID uuid.UUID) ([]approvalmodel.Approval, error)
	// CloseAll ends the run's pending approvals with the final status.
	CloseAll(ctx context.Context, db postgres.DBTX, runID uuid.UUID, to approvalmodel.Status) ([]approvalmodel.Approval, error)
	// ExpireForRun expires the run's pending approvals whose time is up; a not-yet-due row is left alone.
	ExpireForRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]approvalmodel.Approval, error)
	// ExpiryCandidates is a plain cross-tenant read with no row lock: one row per run that has a due approval, oldest
	// first. The close that follows is guarded by the run lock (R4). A conversation without a user (widget) is skipped:
	// the close needs its owner, and a widget has no tools to approve.
	ExpiryCandidates(ctx context.Context, db postgres.DBTX, limit int) ([]approvalmodel.ExpiryCandidate, error)
}

type approvalRepo struct{}

func NewApprovalRepo() ApprovalRepo { return approvalRepo{} }

func (approvalRepo) InsertAll(ctx context.Context, db postgres.DBTX, approvals []approvalmodel.Approval) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	for _, a := range approvals {
		_, err := db.Exec(ctx, `INSERT INTO approvals (id, tenant_id, run_id, conversation_id, tool_call_id, tool_name, tool_id, input_sha256,
				status, always, decided_by, decided_at, expires_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			a.ID, tenantID, a.RunID, a.ConversationID, a.ToolCallID, a.ToolName, a.ToolID, a.InputSHA256,
			a.Status, a.Always, a.DecidedBy, a.DecidedAt, a.ExpiresAt)
		if err != nil {
			return fmt.Errorf("insert approval: %w", err)
		}
	}
	return nil
}

func (approvalRepo) ForRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]approvalmodel.Approval, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+approvalColumns+` FROM approvals a WHERE a.run_id = $1 AND a.tenant_id = $2
		ORDER BY a.created_at, a.tool_call_id`, runID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list approvals: %w", err)
	}
	return collect(rows)
}

func (approvalRepo) ConsumeAll(ctx context.Context, db postgres.DBTX, runID uuid.UUID, decisions []approvalmodel.Decision, userID uuid.UUID) ([]approvalmodel.Approval, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	ids, calls := make([]string, len(decisions)), make([]string, len(decisions))
	approved, always := make([]bool, len(decisions)), make([]bool, len(decisions))
	for i, d := range decisions {
		ids[i], calls[i], approved[i], always[i] = d.ApprovalID, d.ToolCallID, d.Approved, d.Always
	}
	// "Always allow" only means something on an approval; a denial never carries it.
	rows, err := db.Query(ctx, `UPDATE approvals a SET status = CASE WHEN d.approved THEN 'approved' ELSE 'denied' END,
			always = d.approved AND d.always, decided_by = $3, decided_at = now()
		FROM unnest($4::text[], $5::text[], $6::bool[], $7::bool[]) AS d(id, tool_call_id, approved, always)
		WHERE a.id = d.id AND a.tool_call_id = d.tool_call_id AND a.run_id = $1 AND a.tenant_id = $2
			AND a.status = 'pending' AND a.expires_at > now()
		RETURNING `+approvalColumns, runID, tenantID, userID, ids, calls, approved, always)
	if err != nil {
		return nil, fmt.Errorf("consume approvals: %w", err)
	}
	return collect(rows)
}

func (approvalRepo) CloseAll(ctx context.Context, db postgres.DBTX, runID uuid.UUID, to approvalmodel.Status) ([]approvalmodel.Approval, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `UPDATE approvals a SET status = $3, decided_at = now()
		WHERE a.run_id = $1 AND a.tenant_id = $2 AND a.status = 'pending' RETURNING `+approvalColumns, runID, tenantID, to)
	if err != nil {
		return nil, fmt.Errorf("close approvals: %w", err)
	}
	return collect(rows)
}

func (approvalRepo) ExpireForRun(ctx context.Context, db postgres.DBTX, runID uuid.UUID) ([]approvalmodel.Approval, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `UPDATE approvals a SET status = 'expired', decided_at = now()
		WHERE a.run_id = $1 AND a.tenant_id = $2 AND a.status = 'pending' AND a.expires_at <= now() RETURNING `+approvalColumns, runID, tenantID)
	if err != nil {
		return nil, fmt.Errorf("expire approvals: %w", err)
	}
	return collect(rows)
}

func (approvalRepo) ExpiryCandidates(ctx context.Context, db postgres.DBTX, limit int) ([]approvalmodel.ExpiryCandidate, error) {
	rows, err := db.Query(ctx, `SELECT a.tenant_id, c.user_id, a.conversation_id, a.run_id
		FROM approvals a JOIN conversations c ON c.id = a.conversation_id AND c.tenant_id = a.tenant_id
		WHERE a.status = 'pending' AND a.expires_at <= now() AND c.user_id IS NOT NULL
		GROUP BY a.tenant_id, c.user_id, a.conversation_id, a.run_id
		ORDER BY min(a.expires_at), a.run_id LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("list expiry candidates: %w", err)
	}
	defer rows.Close()
	out := make([]approvalmodel.ExpiryCandidate, 0)
	for rows.Next() {
		var c approvalmodel.ExpiryCandidate
		if err := rows.Scan(&c.TenantID, &c.UserID, &c.ConversationID, &c.RunID); err != nil {
			return nil, fmt.Errorf("scan expiry candidate: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate expiry candidates: %w", err)
	}
	return out, nil
}

func collect(rows pgx.Rows) ([]approvalmodel.Approval, error) {
	defer rows.Close()
	out := make([]approvalmodel.Approval, 0)
	for rows.Next() {
		var a approvalmodel.Approval
		if err := rows.Scan(&a.ID, &a.RunID, &a.ConversationID, &a.ToolCallID, &a.ToolName, &a.ToolID, &a.InputSHA256, &a.Status, &a.Always,
			&a.DecidedBy, &a.DecidedAt, &a.ExpiresAt, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan approval: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate approvals: %w", err)
	}
	return out, nil
}
