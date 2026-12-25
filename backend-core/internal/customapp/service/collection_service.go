package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type CollectionRepository interface {
	Source(context.Context, postgres.DBTX, model.SourceKind, uuid.UUID) (model.CollectionSource, error)
	Tools(context.Context, postgres.DBTX, uuid.UUID, *pagination.Position, int) ([]model.ExternalToolRow, error)
	Names(context.Context, postgres.DBTX, uuid.UUID) ([]string, error)
	Manifest(context.Context, postgres.DBTX, model.App) (model.Manifest, error)
	Versions(context.Context, postgres.DBTX, uuid.UUID, *pagination.Position, int) ([]model.AppVersion, error)
	AgentSources(context.Context, postgres.DBTX, uuid.UUID, *pagination.Position, int) ([]model.NamedSource, error)
}

type AgentSourcesReader interface {
	AgentSources(context.Context, uuid.UUID) (model.AgentSources, error)
}

type CollectionService interface {
	App(context.Context, uuid.UUID) (model.App, error)
	Tools(context.Context, model.SourceKind, uuid.UUID, pagination.Params) (pagination.Page[model.ToolView], error)
	Versions(context.Context, uuid.UUID, pagination.Params) (pagination.Page[model.AppVersion], *uuid.UUID, error)
	AgentSources(context.Context, uuid.UUID, pagination.Params) (model.AgentSources, string, error)
}

type CollectionServiceImpl struct {
	db     postgres.DBTX
	repo   CollectionRepository
	agents AgentSourcesReader
}

func NewCollectionService(db postgres.DBTX, repo CollectionRepository, agents AgentSourcesReader) CollectionService {
	return &CollectionServiceImpl{db: db, repo: repo, agents: agents}
}

func (s *CollectionServiceImpl) App(ctx context.Context, id uuid.UUID) (model.App, error) {
	source, err := s.repo.Source(ctx, s.db, model.SourceKindApp, id)
	return source.App, errors.Normalize(err)
}

// uuidPosition is the page position of a listing ordered by (value, id); a first page has none.
func uuidPosition(cursor string) (*pagination.Position, error) {
	if cursor == "" {
		return nil, nil
	}
	position, err := pagination.Decode(cursor)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(position.ID); err != nil {
		return nil, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	return &position, nil
}

func (s *CollectionServiceImpl) Tools(ctx context.Context, kind model.SourceKind, id uuid.UUID, params pagination.Params) (pagination.Page[model.ToolView], error) {
	after, err := uuidPosition(params.Cursor)
	if err != nil {
		return pagination.Page[model.ToolView]{}, err
	}
	source, err := s.repo.Source(ctx, s.db, kind, id)
	if stderrors.Is(err, errors.ErrComposioNotConfigured) {
		return pagination.Page[model.ToolView]{Items: []model.ToolView{}}, nil
	}
	if err != nil {
		return pagination.Page[model.ToolView]{}, errors.Normalize(err)
	}
	rows, err := s.repo.Tools(ctx, s.db, source.ID, after, params.Fetch())
	if err != nil {
		return pagination.Page[model.ToolView]{}, errors.Normalize(err)
	}
	views, err := s.toolViews(ctx, source, rows)
	if err != nil {
		return pagination.Page[model.ToolView]{}, errors.Normalize(err)
	}
	return pagination.Trim(views, params, func(tool model.ToolView) string { return pagination.Encode(tool.Name, tool.ID.String()) }), nil
}

func (s *CollectionServiceImpl) toolViews(ctx context.Context, source model.CollectionSource, rows []model.ExternalToolRow) ([]model.ToolView, error) {
	names := map[string]string{}
	definitions := map[string]model.ToolDef{}
	if source.Kind == model.SourceKindMCP {
		siblings, err := s.repo.Names(ctx, s.db, source.ID)
		if err != nil {
			return nil, err
		}
		names = mcpmodel.ModelToolNames(source.Slug, siblings)
	}
	if source.Kind == model.SourceKindApp {
		manifest, err := s.repo.Manifest(ctx, s.db, source.App)
		if err != nil {
			return nil, err
		}
		for _, def := range manifest.Tools {
			definitions[def.Name] = def
		}
	}
	views := make([]model.ToolView, 0, len(rows))
	for _, row := range rows {
		views = append(views, collectionToolView(source, row, names, definitions))
	}
	return views, nil
}

func collectionToolView(source model.CollectionSource, row model.ExternalToolRow, names map[string]string, definitions map[string]model.ToolDef) model.ToolView {
	view := model.ToolView{Tool: row.Tool, ModelName: row.Name, External: &row}
	switch source.Kind {
	case model.SourceKindMCP:
		view.ModelName = names[row.Name]
	case model.SourceKindApp:
		view.External = nil
		view.ModelName = model.ModelToolName(source.Slug, row.Name)
		if def, ok := definitions[row.Name]; ok {
			view.Def = &def
			view.ManifestPublic = def.Public
		}
	}
	return view
}

func (s *CollectionServiceImpl) Versions(ctx context.Context, id uuid.UUID, params pagination.Params) (pagination.Page[model.AppVersion], *uuid.UUID, error) {
	after, err := uuidPosition(params.Cursor)
	if err == nil && after != nil {
		// The key is a timestamp the SQL casts; a junk one must be a 400, not a database error.
		_, err = time.Parse(time.RFC3339Nano, after.Key)
		if err != nil {
			err = errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
	}
	if err != nil {
		return pagination.Page[model.AppVersion]{}, nil, err
	}
	source, err := s.repo.Source(ctx, s.db, model.SourceKindApp, id)
	if err != nil {
		return pagination.Page[model.AppVersion]{}, nil, errors.Normalize(err)
	}
	rows, err := s.repo.Versions(ctx, s.db, id, after, params.Fetch())
	if err != nil {
		return pagination.Page[model.AppVersion]{}, nil, errors.Normalize(err)
	}
	return pagination.Trim(rows, params, func(version model.AppVersion) string {
		return pagination.Encode(version.CreatedAt.UTC().Format(time.RFC3339Nano), version.ID.String())
	}), source.App.ActiveVersionID, nil
}

func (s *CollectionServiceImpl) AgentSources(ctx context.Context, id uuid.UUID, params pagination.Params) (model.AgentSources, string, error) {
	after, err := uuidPosition(params.Cursor)
	if err != nil {
		return model.AgentSources{}, "", err
	}
	selection, err := s.agents.AgentSources(ctx, id)
	if err != nil {
		return model.AgentSources{}, "", err
	}
	rows, err := s.repo.AgentSources(ctx, s.db, id, after, params.Fetch())
	if err != nil {
		return model.AgentSources{}, "", errors.Normalize(err)
	}
	page := pagination.Trim(rows, params, func(source model.NamedSource) string { return pagination.Encode(source.Name, source.ID.String()) })
	selection.SourceIDs = make([]uuid.UUID, 0, len(page.Items))
	for _, source := range page.Items {
		selection.SourceIDs = append(selection.SourceIDs, source.ID)
	}
	return selection, page.NextCursor, nil
}
