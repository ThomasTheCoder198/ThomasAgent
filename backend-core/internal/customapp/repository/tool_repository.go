package repository

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// toolColumns reads the source kind with the row: an App tool and an MCP tool are edited by different rules.
const toolColumns = `t.id, t.source_id, t.name, t.policy, t.public, t.fingerprint, t.needs_review, t.missing,
	(SELECT s.kind FROM tool_sources s WHERE s.id = t.source_id AND s.tenant_id = t.tenant_id)`

// externalColumns adds the stored definition and, for an MCP source, the server's id and slug (empty for Composio).
const externalColumns = toolColumns + `, t.description, t.input_schema, t.annotations,
	(SELECT m.id FROM mcp_servers m WHERE m.source_id = t.source_id AND m.tenant_id = t.tenant_id),
	(SELECT m.slug FROM mcp_servers m WHERE m.source_id = t.source_id AND m.tenant_id = t.tenant_id)`

// liveSourceClause keeps a tool of a soft-deleted app or MCP server out of reads and writes (index "Soft delete"):
// a Composio source (M3b) has neither row to delete and passes.
const liveSourceClause = `NOT EXISTS (SELECT 1 FROM tool_sources s JOIN apps a ON a.id = s.app_id AND a.tenant_id = s.tenant_id
		WHERE s.id = t.source_id AND s.tenant_id = t.tenant_id AND a.deleted_at IS NOT NULL)
	AND NOT EXISTS (SELECT 1 FROM mcp_servers m WHERE m.source_id = t.source_id AND m.tenant_id = t.tenant_id AND m.deleted_at IS NOT NULL)`

// ToolRepo stores the operator's per-tool rows; every method scopes by the tenant in ctx.
type ToolRepo interface {
	// InsertSource creates a tool_sources row for a source kind that has no app row (mcp, composio) and returns its id.
	InsertSource(ctx context.Context, db postgres.DBTX, kind appmodel.SourceKind) (uuid.UUID, error)
	ListBySource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.Tool, error)
	Upsert(ctx context.Context, db postgres.DBTX, tool appmodel.Tool) (appmodel.Tool, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.Tool, error)
	Update(ctx context.Context, db postgres.DBTX, tool appmodel.Tool) error
	// SetPolicyAlwaysAllow is the "always allow" of an approval (OD-3): an `ask` tool of a live app in the tenant becomes
	// `auto`. changed=false (and from empty) means there was nothing to change: the tool or its app is gone, it belongs to
	// another org, or its policy is no longer `ask` (an operator who set `off` or `auto` meanwhile is not overridden).
	SetPolicyAlwaysAllow(ctx context.Context, db postgres.DBTX, toolID uuid.UUID) (from appmodel.Policy, changed bool, err error)
	// SourceOfTool names the live App or MCP server and the tool's own name behind a tool row; found=false when the tool
	// or its App or server is gone or belongs to another org.
	SourceOfTool(ctx context.Context, db postgres.DBTX, toolID uuid.UUID) (ref appmodel.ToolSourceRef, found bool, err error)
	// ListBySourceWithDetails is ListBySource with the stored definition of an MCP or Composio tool, by name.
	ListBySourceWithDetails(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error)
	// GetExternalForUpdate locks and returns one live MCP or Composio tool, so a PATCH and a sync of it run one at a time.
	GetExternalForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.ExternalToolRow, error)
	// UpsertExternal writes what a sync found. A new row takes the policy the caller chose; an existing row keeps the
	// operator's policy and public flag and takes the new definition, fingerprint, needs_review and missing.
	UpsertExternal(ctx context.Context, db postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error)
	// MarkReviewed clears needs_review; changed=false means the tool was not waiting for review.
	MarkReviewed(ctx context.Context, db postgres.DBTX, id uuid.UUID) (changed bool, err error)
}

type toolRepo struct{}

func NewToolRepo() ToolRepo { return toolRepo{} }

func scanTool(row pgx.Row) (appmodel.Tool, error) {
	var tool appmodel.Tool
	var policy string
	var kind *string
	err := row.Scan(&tool.ID, &tool.SourceID, &tool.Name, &policy, &tool.Public, &tool.Fingerprint, &tool.NeedsReview, &tool.Missing, &kind)
	return finishTool(tool, policy, kind, err)
}

func finishTool(tool appmodel.Tool, policy string, kind *string, err error) (appmodel.Tool, error) {
	switch {
	case stderrors.Is(err, pgx.ErrNoRows):
		return appmodel.Tool{}, errors.ErrToolNotFound
	case err != nil:
		return appmodel.Tool{}, fmt.Errorf("scan tool: %w", err)
	}
	tool.Policy = appmodel.Policy(policy)
	tool.Kind = appmodel.SourceKindApp
	if kind != nil {
		tool.Kind = appmodel.SourceKind(*kind)
	}
	return tool, nil
}

func scanExternal(row pgx.Row) (appmodel.ExternalToolRow, error) {
	var ext appmodel.ExternalToolRow
	var policy string
	var kind, slug *string
	var serverID *uuid.UUID
	err := row.Scan(&ext.ID, &ext.SourceID, &ext.Name, &policy, &ext.Public, &ext.Fingerprint, &ext.NeedsReview, &ext.Missing, &kind,
		&ext.Description, &ext.InputSchema, &ext.Annotations, &serverID, &slug)
	tool, err := finishTool(ext.Tool, policy, kind, err)
	if err != nil {
		return appmodel.ExternalToolRow{}, err
	}
	ext.Tool = tool
	if serverID != nil {
		ext.ServerID = *serverID
	}
	if slug != nil {
		ext.ServerSlug = *slug
	}
	return ext, nil
}

// ListBySource returns the source's tools by name, including those the active version no longer has; a deleted app's
// or MCP server's tools are hidden.
func (toolRepo) ListBySource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.Tool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+toolColumns+` FROM tools t WHERE t.tenant_id = $1 AND t.source_id = $2 AND `+liveSourceClause+` ORDER BY t.name`, tenantID, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list tools: %w", err)
	}
	defer rows.Close()
	tools := []appmodel.Tool{}
	for rows.Next() {
		tool, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		tools = append(tools, tool)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tools: %w", err)
	}
	return tools, nil
}

func (toolRepo) InsertSource(ctx context.Context, db postgres.DBTX, kind appmodel.SourceKind) (uuid.UUID, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	if err := db.QueryRow(ctx, `INSERT INTO tool_sources (tenant_id, kind) VALUES ($1, $2) RETURNING id`, tenantID, kind).Scan(&id); err != nil {
		return uuid.Nil, fmt.Errorf("insert %s tool source: %w", kind, err)
	}
	return id, nil
}

// Upsert writes the tool row keyed by (source, name) and returns what is stored; the id of an existing row wins.
func (toolRepo) Upsert(ctx context.Context, db postgres.DBTX, tool appmodel.Tool) (appmodel.Tool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.Tool{}, err
	}
	return scanTool(db.QueryRow(ctx, `INSERT INTO tools AS t (id, tenant_id, source_id, name, policy, public, fingerprint)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (source_id, name) DO UPDATE
		SET policy = EXCLUDED.policy, public = EXCLUDED.public, fingerprint = EXCLUDED.fingerprint, updated_at = now()
		WHERE t.tenant_id = EXCLUDED.tenant_id
		RETURNING `+toolColumns, tool.ID, tenantID, tool.SourceID, tool.Name, string(tool.Policy), tool.Public, tool.Fingerprint))
}

func (toolRepo) Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.Tool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.Tool{}, err
	}
	return scanTool(db.QueryRow(ctx, `SELECT `+toolColumns+` FROM tools t WHERE t.tenant_id = $1 AND t.id = $2 AND `+liveSourceClause, tenantID, id))
}

// Update writes the operator's choices and the fingerprint of an existing row; the name and source never change.
func (toolRepo) Update(ctx context.Context, db postgres.DBTX, tool appmodel.Tool) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := db.Exec(ctx, `UPDATE tools t SET policy = $3, public = $4, fingerprint = $5, updated_at = now()
		WHERE t.id = $1 AND t.tenant_id = $2 AND `+liveSourceClause, tool.ID, tenantID, string(tool.Policy), tool.Public, tool.Fingerprint)
	if err != nil {
		return fmt.Errorf("update tool: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrToolNotFound
	}
	return nil
}

func (toolRepo) SourceOfTool(ctx context.Context, db postgres.DBTX, toolID uuid.UUID) (appmodel.ToolSourceRef, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.ToolSourceRef{}, false, err
	}
	var (
		ref      appmodel.ToolSourceRef
		kind     string
		appID    *uuid.UUID
		serverID *uuid.UUID
		slug     *string
		toolkits []string
	)
	// A Composio source has no app or server row: its connection row is what says it is live (R17).
	err = db.QueryRow(ctx, `SELECT s.kind, a.id, COALESCE(v.version, ''), m.id, m.slug, t.name, c.toolkits FROM tools t
		JOIN tool_sources s ON s.id = t.source_id AND s.tenant_id = t.tenant_id
		LEFT JOIN apps a ON a.id = s.app_id AND a.tenant_id = s.tenant_id AND a.deleted_at IS NULL
		LEFT JOIN app_versions v ON v.id = a.active_version_id AND v.app_id = a.id AND v.tenant_id = a.tenant_id
		LEFT JOIN mcp_servers m ON m.source_id = s.id AND m.tenant_id = s.tenant_id AND m.deleted_at IS NULL
		LEFT JOIN composio_connections c ON c.source_id = s.id AND c.tenant_id = s.tenant_id
		WHERE t.id = $1 AND t.tenant_id = $2 AND (a.id IS NOT NULL OR m.id IS NOT NULL OR c.source_id IS NOT NULL)`, toolID, tenantID).
		Scan(&kind, &appID, &ref.AppVersion, &serverID, &slug, &ref.ToolName, &toolkits)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return appmodel.ToolSourceRef{}, false, nil
	}
	if err != nil {
		return appmodel.ToolSourceRef{}, false, fmt.Errorf("source of tool: %w", err)
	}
	ref.Kind = appmodel.SourceKind(kind)
	if appID != nil {
		ref.AppID = *appID
	}
	if serverID != nil {
		ref.ServerID = *serverID
	}
	if slug != nil {
		ref.ServerSlug = *slug
	}
	ref.Toolkits = toolkits
	return ref, true, nil
}

func (toolRepo) SetPolicyAlwaysAllow(ctx context.Context, db postgres.DBTX, toolID uuid.UUID) (appmodel.Policy, bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return "", false, err
	}
	// The row is read and changed in one statement; FOR UPDATE keeps a concurrent operator PATCH from interleaving.
	var from string
	err = db.QueryRow(ctx, `WITH old AS (SELECT t.id, t.policy FROM tools t
			WHERE t.id = $1 AND t.tenant_id = $2 AND t.policy = $3 AND `+liveSourceClause+` FOR UPDATE)
		UPDATE tools t SET policy = $4, updated_at = now() FROM old WHERE t.id = old.id AND t.tenant_id = $2 RETURNING old.policy`,
		toolID, tenantID, string(appmodel.PolicyAsk), string(appmodel.PolicyAuto)).Scan(&from)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("set tool policy always allow: %w", err)
	}
	return appmodel.Policy(from), true, nil
}

func (toolRepo) ListBySourceWithDetails(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT `+externalColumns+` FROM tools t WHERE t.tenant_id = $1 AND t.source_id = $2 AND `+liveSourceClause+` ORDER BY t.name`, tenantID, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list external tools: %w", err)
	}
	defer rows.Close()
	out := []appmodel.ExternalToolRow{}
	for rows.Next() {
		ext, err := scanExternal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ext)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list external tools: %w", err)
	}
	return out, nil
}

func (toolRepo) GetExternalForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.ExternalToolRow, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.ExternalToolRow{}, err
	}
	// FOR UPDATE OF t: the subselects in the column list read other tables, which stay unlocked.
	return scanExternal(db.QueryRow(ctx, `SELECT `+externalColumns+` FROM tools t WHERE t.tenant_id = $1 AND t.id = $2 AND `+liveSourceClause+` FOR UPDATE OF t`, tenantID, id))
}

func (toolRepo) UpsertExternal(ctx context.Context, db postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return appmodel.ExternalToolRow{}, err
	}
	var id uuid.UUID
	err = db.QueryRow(ctx, `INSERT INTO tools AS t (id, tenant_id, source_id, name, policy, public, fingerprint, description, input_schema, annotations, needs_review, missing)
		VALUES ($1, $2, $3, $4, $5, false, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (source_id, name) DO UPDATE
		SET fingerprint = EXCLUDED.fingerprint, description = EXCLUDED.description, input_schema = EXCLUDED.input_schema,
			annotations = EXCLUDED.annotations, needs_review = EXCLUDED.needs_review, missing = EXCLUDED.missing, updated_at = now()
		WHERE t.tenant_id = EXCLUDED.tenant_id
		RETURNING t.id`, row.ID, tenantID, row.SourceID, row.Name, string(row.Policy), row.Fingerprint, row.Description,
		nullableJSON(row.InputSchema), nullableJSON(row.Annotations), row.NeedsReview, row.Missing).Scan(&id)
	if err != nil {
		return appmodel.ExternalToolRow{}, fmt.Errorf("upsert external tool: %w", err)
	}
	return scanExternal(db.QueryRow(ctx, `SELECT `+externalColumns+` FROM tools t WHERE t.tenant_id = $1 AND t.id = $2`, tenantID, id))
}

// nullableJSON stores an absent document as NULL, not as an empty jsonb value.
func nullableJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}

func (toolRepo) MarkReviewed(ctx context.Context, db postgres.DBTX, id uuid.UUID) (bool, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return false, err
	}
	tag, err := db.Exec(ctx, `UPDATE tools t SET needs_review = false, updated_at = now()
		WHERE t.id = $1 AND t.tenant_id = $2 AND t.needs_review AND `+liveSourceClause, id, tenantID)
	if err != nil {
		return false, fmt.Errorf("mark tool reviewed: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}
