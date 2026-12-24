package service

import (
	"context"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

// BreakdownService pages the usage aggregates of a UTC range, optionally for one org.
type BreakdownService interface {
	SummaryPage(ctx context.Context, from, to, orgID string, params pagination.Params) (model.Summary, string, error)
	Days(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.DayRow], error)
	Models(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.ModelRow], error)
	Roles(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.RoleRow], error)
	Tools(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.ToolRow], error)
}
type BreakdownServiceImpl struct{ usage UsageService }

func NewBreakdownService(usage UsageService) BreakdownService {
	return &BreakdownServiceImpl{usage: usage}
}
func (s *BreakdownServiceImpl) Days(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.DayRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, orgID)
	if err != nil {
		return pagination.Page[model.DayRow]{}, err
	}
	return pageBreakdown(summary.ByDay, params, breakdownDays, dayKey)
}
func (s *BreakdownServiceImpl) Models(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.ModelRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, orgID)
	if err != nil {
		return pagination.Page[model.ModelRow]{}, err
	}
	return pageBreakdown(summary.ByModel, params, breakdownModels, modelKey)
}
func (s *BreakdownServiceImpl) Roles(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.RoleRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, orgID)
	if err != nil {
		return pagination.Page[model.RoleRow]{}, err
	}
	return pageBreakdown(summary.ByRole, params, breakdownRoles, roleKey)
}
func (s *BreakdownServiceImpl) Tools(ctx context.Context, from, to, orgID string, params pagination.Params) (pagination.Page[model.ToolRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, orgID)
	if err != nil {
		return pagination.Page[model.ToolRow]{}, err
	}
	return pageBreakdown(summary.Tools, params, breakdownTools, toolKey)
}

const (
	breakdownDays   = "days"
	breakdownModels = "models"
	breakdownRoles  = "roles"
	breakdownTools  = "tools"
)

// The sort key of each breakdown row; a cursor from the summary and one from a collection route must agree.
func dayKey(row model.DayRow) string     { return row.Day.UTC().Format(time.RFC3339Nano) }
func modelKey(row model.ModelRow) string { return row.Provider + "|" + row.ModelRef }
func roleKey(row model.RoleRow) string   { return row.Role }
func toolKey(row model.ToolRow) string   { return row.Tool }

func pageBreakdown[T any](rows []T, params pagination.Params, group string, keyOf func(T) string) (pagination.Page[T], error) {
	if params.Cursor != "" {
		position, err := pagination.Decode(params.Cursor)
		if err != nil {
			return pagination.Page[T]{}, err
		}
		if position.ID != group {
			return pagination.Page[T]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
	}
	return pagination.FromSlice(rows, params, func(row T) pagination.Position { return pagination.Position{Key: keyOf(row), ID: group} })
}
