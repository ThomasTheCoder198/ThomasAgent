package repository

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// auditActionToolCall is audit_events.action of one tool call (R20). It is spliced into the SQL, not bound, so the
// planner can match the partial index idx_audit_events_tool_calls even with a generic plan.
const auditActionToolCall = "tool.call"

const toolCallsSelect = `SELECT id, created_at, target_id, metadata FROM audit_events
	WHERE tenant_id = $1 AND action = '` + auditActionToolCall + `'
	AND ($2::text = '' OR metadata->>'appId' = $2)
	AND ($3::timestamptz IS NULL OR (created_at, id) < ($3::timestamptz, $4::uuid))
	ORDER BY created_at DESC, id DESC LIMIT $5`

// ToolCallRepo reads the audit rows of tool calls; every method scopes by the tenant in ctx.
type ToolCallRepo interface {
	// List returns up to limit rows newest first, strictly older than after when it is set, of one app when appID is set.
	List(ctx context.Context, db postgres.DBTX, appID *uuid.UUID, after *appmodel.ToolCallPosition, limit int) ([]appmodel.ToolCallRow, error)
}

type toolCallRepo struct{}

func NewToolCallRepo() ToolCallRepo { return toolCallRepo{} }

// toolCallMetadata is audit_events.metadata of a tool call; every field is optional (a KB call has no app).
type toolCallMetadata struct {
	Tool       string  `json:"tool"`
	Status     string  `json:"status"`
	ErrorCode  string  `json:"errorCode"`
	Source     string  `json:"source"`
	AppVersion string  `json:"appVersion"`
	ApprovalID string  `json:"approvalId"`
	Channel    string  `json:"channel"`
	RunID      string  `json:"runId"`
	DurationMS float64 `json:"durationMs"`
}

func (toolCallRepo) List(ctx context.Context, db postgres.DBTX, appID *uuid.UUID, after *appmodel.ToolCallPosition, limit int) ([]appmodel.ToolCallRow, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	appFilter := ""
	if appID != nil {
		appFilter = appID.String()
	}
	var afterAt, afterID any // nil binds as NULL: the first page
	if after != nil {
		afterAt, afterID = after.At, after.ID
	}
	rows, err := db.Query(ctx, toolCallsSelect, tenantID, appFilter, afterAt, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("list tool calls: %w", err)
	}
	defer rows.Close()
	calls := []appmodel.ToolCallRow{}
	for rows.Next() {
		var row appmodel.ToolCallRow
		var target string
		var raw []byte
		if err := rows.Scan(&row.ID, &row.At, &target, &raw); err != nil {
			return nil, fmt.Errorf("scan tool call: %w", err)
		}
		var meta toolCallMetadata
		if err := json.Unmarshal(raw, &meta); err != nil {
			return nil, fmt.Errorf("decode tool call metadata: %w", err)
		}
		calls = append(calls, newToolCallRow(row, target, meta))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tool calls: %w", err)
	}
	return calls, nil
}

// newToolCallRow fills the row from the audit metadata; the model-visible name in target_id stands in for a missing `tool`.
func newToolCallRow(row appmodel.ToolCallRow, target string, meta toolCallMetadata) appmodel.ToolCallRow {
	row.Tool, row.Status, row.ErrorCode, row.Source = meta.Tool, meta.Status, meta.ErrorCode, meta.Source
	row.AppVersion, row.ApprovalID, row.Channel, row.DurationMS = meta.AppVersion, meta.ApprovalID, meta.Channel, int64(meta.DurationMS)
	if row.Tool == "" {
		row.Tool = target
	}
	if runID, err := uuid.Parse(meta.RunID); err == nil {
		row.RunID = &runID
	}
	return row
}
