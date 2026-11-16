package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// These joins also serve the PUT cap check and runtime offer reads. Counts never fetch definitions into Go.
const sourceEligibleCTE = `WITH eligible AS (
 SELECT s.id AS source_id` + offeredAppFrom + ` AND $3='app'
 UNION ALL SELECT s.id` + offeredMCPFrom + ` AND $3='mcp'
 UNION ALL SELECT s.id` + offeredComposioFrom + ` AND $3='composio'
), tool_counts AS (SELECT source_id,count(*) AS tool_count FROM eligible GROUP BY source_id),
reviews AS (SELECT source_id,count(*) AS review_count FROM tools WHERE tenant_id=$1 AND needs_review AND NOT missing GROUP BY source_id),`

const sourceOptionsCTE = ` sources AS (
 SELECT a.id,s.id AS source_id,s.kind,a.name,a.slug,NULL::text AS status,a.active_version_id IS NOT NULL AS has_active_version
 FROM tool_sources s JOIN apps a ON a.id=s.app_id AND a.tenant_id=s.tenant_id AND a.deleted_at IS NULL
 WHERE s.tenant_id=$1 AND s.kind=$3 AND $3='app'
 UNION ALL
 SELECT m.id,s.id,s.kind,m.name,m.slug,m.status,NULL::boolean
 FROM tool_sources s JOIN mcp_servers m ON m.source_id=s.id AND m.tenant_id=s.tenant_id AND m.deleted_at IS NULL
 WHERE s.tenant_id=$1 AND s.kind=$3 AND $3='mcp'
 UNION ALL
 SELECT s.id,s.id,s.kind,'Composio','composio',c.status,NULL::boolean
 FROM tool_sources s JOIN composio_connections c ON c.source_id=s.id AND c.tenant_id=s.tenant_id
 WHERE s.tenant_id=$1 AND s.kind=$3 AND $3='composio'
), options AS (
 SELECT s.*,EXISTS(SELECT 1 FROM agent_tool_sources a WHERE a.tenant_id=$1 AND a.agent_id=$2 AND a.source_id=s.source_id) AS enabled,
 COALESCE(r.review_count,0) AS review_count,
 (COALESCE(s.status <> 'ok',false) OR s.has_active_version=false OR COALESCE(r.review_count,0)>0) IS TRUE AS attention
 FROM sources s LEFT JOIN reviews r ON r.source_id=s.source_id
 WHERE ($4::text IS NULL OR public.f_unaccent_fold(s.name) LIKE public.f_unaccent_fold($4) OR public.f_unaccent_fold(s.slug) LIKE public.f_unaccent_fold($4))
) `

type SourceOptionRepo interface {
	Counts(context.Context, postgres.DBTX, uuid.UUID, model.SourceOptionQuery) (model.SourceCounts, bool, error)
	List(context.Context, postgres.DBTX, uuid.UUID, model.SourceOptionQuery, *pagination.Position) ([]model.SourceOption, error)
}

type sourceOptionRepo struct{}

func NewSourceOptionRepo() SourceOptionRepo { return sourceOptionRepo{} }

func (sourceOptionRepo) Counts(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, q model.SourceOptionQuery) (model.SourceCounts, bool, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.SourceCounts{}, false, err
	}
	var counts model.SourceCounts
	var exists bool
	// The existence check shares the count query, including when there are no matching sources.
	err = db.QueryRow(ctx, `WITH reviews AS (SELECT source_id,count(*) AS review_count FROM tools WHERE tenant_id=$1 AND needs_review AND NOT missing GROUP BY source_id),`+sourceOptionsCTE+`
 SELECT count(*),count(*) FILTER(WHERE enabled),count(*) FILTER(WHERE attention),
 EXISTS(SELECT 1 FROM agents WHERE tenant_id=$1 AND id=$2) FROM options`, org, agentID, q.Kind, pagination.SearchPattern(q.Text)).Scan(&counts.All, &counts.Enabled, &counts.Attention, &exists)
	return counts, exists, err
}

func (sourceOptionRepo) List(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, q model.SourceOptionQuery, after *pagination.Position) ([]model.SourceOption, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	key, id := collectionAfter(after)
	rows, err := db.Query(ctx, sourceEligibleCTE+sourceOptionsCTE+`
 SELECT o.id,o.source_id,o.kind,o.name,o.slug,COALESCE(o.status,''),o.enabled,COALESCE(t.tool_count,0),o.review_count,o.has_active_version
 FROM options o LEFT JOIN tool_counts t ON t.source_id=o.source_id
 WHERE ($5='all' OR ($5='enabled' AND o.enabled) OR ($5='attention' AND o.attention))
 AND ($6::text IS NULL OR (o.name,o.id)>($6,$7::uuid)) ORDER BY o.name,o.id LIMIT $8`, org, agentID, q.Kind, pagination.SearchPattern(q.Text), q.Scope, key, id, q.Params.Fetch())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.SourceOption{}
	for rows.Next() {
		var row model.SourceOption
		if err := rows.Scan(&row.ID, &row.SourceID, &row.Kind, &row.Name, &row.Slug, &row.Status, &row.Enabled, &row.ToolCount, &row.ReviewCount, &row.HasActiveVersion); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
