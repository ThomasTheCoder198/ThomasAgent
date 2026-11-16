package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type SourceOptionRepository interface {
	Counts(context.Context, postgres.DBTX, uuid.UUID, model.SourceOptionQuery) (model.SourceCounts, bool, error)
	List(context.Context, postgres.DBTX, uuid.UUID, model.SourceOptionQuery, *pagination.Position) ([]model.SourceOption, error)
}

type SourceOptionService interface {
	List(context.Context, uuid.UUID, model.SourceOptionQuery) (model.SourceOptionPage, error)
}

type SourceOptionServiceImpl struct {
	db   postgres.DBTX
	repo SourceOptionRepository
}

func NewSourceOptionService(db postgres.DBTX, repo SourceOptionRepository) SourceOptionService {
	return &SourceOptionServiceImpl{db: db, repo: repo}
}

func (s *SourceOptionServiceImpl) List(ctx context.Context, agentID uuid.UUID, q model.SourceOptionQuery) (model.SourceOptionPage, error) {
	out := model.SourceOptionPage{}
	if q.Scope == "" {
		q.Scope = model.SourceScopeAll
	}
	if err := validateSourceOptionQuery(q); err != nil {
		return out, err
	}
	after, err := collectionPosition(q.Params.Cursor)
	if err != nil {
		return out, err
	}
	counts, exists, err := s.repo.Counts(ctx, s.db, agentID, q)
	if err != nil {
		return out, errors.Normalize(err)
	}
	if !exists {
		return out, errors.ErrAgentNotFound
	}
	rows, err := s.repo.List(ctx, s.db, agentID, q, after)
	if err != nil {
		return out, errors.Normalize(err)
	}
	out.Page = pagination.Trim(rows, q.Params, func(row model.SourceOption) string { return pagination.Encode(row.Name, row.ID.String()) })
	out.Counts = counts
	return out, nil
}

func validateSourceOptionQuery(q model.SourceOptionQuery) error {
	if q.Kind != model.SourceKindApp && q.Kind != model.SourceKindMCP && q.Kind != model.SourceKindComposio {
		return errors.FieldError(model.QueryKind, errors.FieldCodeInvalid)
	}
	if q.Scope != model.SourceScopeAll && q.Scope != model.SourceScopeEnabled && q.Scope != model.SourceScopeAttention {
		return errors.FieldError(model.QueryScope, errors.FieldCodeInvalid)
	}
	return nil
}
