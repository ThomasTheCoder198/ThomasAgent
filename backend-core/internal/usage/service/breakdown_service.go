package service

import (
	"context"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

type BreakdownService interface {
	SummaryPage(context.Context, string, string, string, pagination.Params) (model.Summary, string, error)
	Days(context.Context, string, string, string, pagination.Params) (pagination.Page[model.DayRow], error)
	Models(context.Context, string, string, string, pagination.Params) (pagination.Page[model.ModelRow], error)
	Roles(context.Context, string, string, string, pagination.Params) (pagination.Page[model.RoleRow], error)
	Tools(context.Context, string, string, string, pagination.Params) (pagination.Page[model.ToolRow], error)
}
type BreakdownServiceImpl struct{ usage UsageService }

func NewBreakdownService(usage UsageService) BreakdownService {
	return &BreakdownServiceImpl{usage: usage}
}
func (s *BreakdownServiceImpl) Days(ctx context.Context, from, to, org string, params pagination.Params) (pagination.Page[model.DayRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, org)
	if err != nil {
		return pagination.Page[model.DayRow]{}, err
	}
	return pageBreakdown(summary.ByDay, params, breakdownDays, func(row model.DayRow) string { return row.Day.UTC().Format(time.RFC3339Nano) })
}
func (s *BreakdownServiceImpl) Models(ctx context.Context, from, to, org string, params pagination.Params) (pagination.Page[model.ModelRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, org)
	if err != nil {
		return pagination.Page[model.ModelRow]{}, err
	}
	return pageBreakdown(summary.ByModel, params, breakdownModels, func(row model.ModelRow) string { return row.Provider + "|" + row.ModelRef })
}
func (s *BreakdownServiceImpl) Roles(ctx context.Context, from, to, org string, params pagination.Params) (pagination.Page[model.RoleRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, org)
	if err != nil {
		return pagination.Page[model.RoleRow]{}, err
	}
	return pageBreakdown(summary.ByRole, params, breakdownRoles, func(row model.RoleRow) string { return row.Role })
}
func (s *BreakdownServiceImpl) Tools(ctx context.Context, from, to, org string, params pagination.Params) (pagination.Page[model.ToolRow], error) {
	summary, err := s.usage.Summary(ctx, from, to, org)
	if err != nil {
		return pagination.Page[model.ToolRow]{}, err
	}
	return pageBreakdown(summary.Tools, params, breakdownTools, func(row model.ToolRow) string { return row.Tool })
}

const (
	breakdownDays   = "days"
	breakdownModels = "models"
	breakdownRoles  = "roles"
	breakdownTools  = "tools"
)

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
