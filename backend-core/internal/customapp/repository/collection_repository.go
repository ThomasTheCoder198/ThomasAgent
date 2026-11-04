package repository

import (
	"context"
	stderrors "errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

type CollectionRepo interface {
	Source(context.Context, postgres.DBTX, model.SourceKind, uuid.UUID) (model.CollectionSource, error)
	Tools(context.Context, postgres.DBTX, uuid.UUID, *pagination.Position, int) ([]model.ExternalToolRow, error)
	Names(context.Context, postgres.DBTX, uuid.UUID) ([]string, error)
	Versions(context.Context, postgres.DBTX, uuid.UUID, *pagination.Position, int) ([]model.AppVersion, error)
	Manifest(context.Context, postgres.DBTX, model.App) (model.Manifest, error)
	AgentSources(context.Context, postgres.DBTX, uuid.UUID, *pagination.Position, int) ([]model.NamedSource, error)
}

type collectionRepo struct{}

func NewCollectionRepo() CollectionRepo { return collectionRepo{} }

func (collectionRepo) Source(ctx context.Context, db postgres.DBTX, kind model.SourceKind, id uuid.UUID) (model.CollectionSource, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return model.CollectionSource{}, err
	}
	result := model.CollectionSource{Kind: kind}
	if kind == model.SourceKindApp {
		app, err := (appRepo{}).Get(ctx, db, id)
		result.ID, result.Slug, result.App = app.SourceID, app.Slug, app
		return result, err
	}
	query := `SELECT source_id,slug FROM mcp_servers WHERE tenant_id=$1 AND id=$2 AND deleted_at IS NULL`
	args := []any{org, id}
	missing := errors.ErrMCPServerNotFound
	if kind == model.SourceKindComposio {
		query = `SELECT source_id,'composio' FROM composio_connections WHERE tenant_id=$1`
		args = []any{org}
		missing = errors.ErrComposioNotConfigured
	}
	err = db.QueryRow(ctx, query, args...).Scan(&result.ID, &result.Slug)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return result, missing
	}
	return result, err
}

func collectionAfter(after *pagination.Position) (any, any) {
	if after == nil {
		return nil, nil
	}
	return after.Key, after.ID
}

func (collectionRepo) Tools(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID, after *pagination.Position, limit int) ([]model.ExternalToolRow, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	key, id := collectionAfter(after)
	rows, err := db.Query(ctx, `SELECT `+externalColumns+` FROM tools t WHERE t.tenant_id=$1 AND t.source_id=$2 AND `+liveSourceClause+`
	AND ($3::text IS NULL OR (t.name,t.id)>($3,$4::uuid)) ORDER BY t.name,t.id LIMIT $5`, org, sourceID, key, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.ExternalToolRow{}
	for rows.Next() {
		item, err := scanExternal(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (collectionRepo) Names(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]string, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT name FROM tools WHERE tenant_id=$1 AND source_id=$2 ORDER BY name`, org, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func (collectionRepo) Manifest(ctx context.Context, db postgres.DBTX, app model.App) (model.Manifest, error) {
	if app.ActiveVersionID == nil {
		return model.Manifest{}, nil
	}
	version, err := (appRepo{}).GetVersion(ctx, db, app.ID, *app.ActiveVersionID)
	return version.Manifest, err
}

func (collectionRepo) Versions(ctx context.Context, db postgres.DBTX, appID uuid.UUID, after *pagination.Position, limit int) ([]model.AppVersion, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	key, id := collectionAfter(after)
	rows, err := db.Query(ctx, `SELECT `+versionColumns+` FROM app_versions WHERE tenant_id=$1 AND app_id=$2
	AND ($3::timestamptz IS NULL OR (created_at,id)<($3::timestamptz,$4::uuid)) ORDER BY created_at DESC,id DESC LIMIT $5`, org, appID, key, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.AppVersion{}
	for rows.Next() {
		item, err := scanVersion(rows, false)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (collectionRepo) AgentSources(ctx context.Context, db postgres.DBTX, agentID uuid.UUID, after *pagination.Position, limit int) ([]model.NamedSource, error) {
	org, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	key, id := collectionAfter(after)
	rows, err := db.Query(ctx, `WITH named AS (
	SELECT s.id,COALESCE(a.name,m.name,'Composio') AS name FROM agent_tool_sources enabled
	JOIN tool_sources s ON s.id=enabled.source_id AND s.tenant_id=enabled.tenant_id
	LEFT JOIN apps a ON a.id=s.app_id AND a.tenant_id=s.tenant_id
	LEFT JOIN mcp_servers m ON m.source_id=s.id AND m.tenant_id=s.tenant_id
	WHERE enabled.tenant_id=$1 AND enabled.agent_id=$2)
	SELECT id,name FROM named WHERE ($3::text IS NULL OR (name,id)>($3,$4::uuid)) ORDER BY name,id LIMIT $5`, org, agentID, key, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.NamedSource{}
	for rows.Next() {
		var item model.NamedSource
		if err := rows.Scan(&item.ID, &item.Name); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
