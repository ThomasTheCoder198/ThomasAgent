package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const summaryCursorID = "usage"
const summaryBreakdownCount = 4

// Each breakdown advances independently; exhausted groups stay empty while longer groups continue.
func (s *BreakdownServiceImpl) SummaryPage(ctx context.Context, from, to, org string, params pagination.Params) (model.Summary, string, error) {
	state, err := summaryPosition(params.Cursor)
	if err != nil {
		return model.Summary{}, "", err
	}
	summary, err := s.usage.Summary(ctx, from, to, org)
	if err != nil {
		return model.Summary{}, "", err
	}
	next := map[string]string{}
	summary.ByDay, next[breakdownDays], err = summaryRows(summary.ByDay, params, state, breakdownDays, func(row model.DayRow) string { return row.Day.UTC().Format(time.RFC3339Nano) })
	if err != nil {
		return model.Summary{}, "", err
	}
	summary.ByModel, next[breakdownModels], err = summaryRows(summary.ByModel, params, state, breakdownModels, func(row model.ModelRow) string { return row.Provider + "|" + row.ModelRef })
	if err != nil {
		return model.Summary{}, "", err
	}
	summary.ByRole, next[breakdownRoles], err = summaryRows(summary.ByRole, params, state, breakdownRoles, func(row model.RoleRow) string { return row.Role })
	if err != nil {
		return model.Summary{}, "", err
	}
	summary.Tools, next[breakdownTools], err = summaryRows(summary.Tools, params, state, breakdownTools, func(row model.ToolRow) string { return row.Tool })
	if err != nil {
		return model.Summary{}, "", err
	}
	for _, cursor := range next {
		if cursor != "" {
			encoded, err := json.Marshal(next)
			if err != nil {
				return model.Summary{}, "", errors.ErrInternalError.WithCause(err)
			}
			return summary, pagination.Encode(string(encoded), summaryCursorID), nil
		}
	}
	return summary, "", nil
}

func summaryPosition(cursor string) (map[string]string, error) {
	if cursor == "" {
		return nil, nil
	}
	position, err := pagination.Decode(cursor)
	if err != nil {
		return nil, err
	}
	var state map[string]string
	if position.ID != summaryCursorID || json.Unmarshal([]byte(position.Key), &state) != nil || len(state) != summaryBreakdownCount {
		return nil, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	for _, group := range []string{breakdownDays, breakdownModels, breakdownRoles, breakdownTools} {
		if _, ok := state[group]; !ok {
			return nil, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
	}
	return state, nil
}

func summaryRows[T any](rows []T, params pagination.Params, state map[string]string, group string, keyOf func(T) string) ([]T, string, error) {
	if state != nil && state[group] == "" {
		return []T{}, "", nil
	}
	params.Cursor = state[group]
	page, err := pageBreakdown(rows, params, group, keyOf)
	return page.Items, page.NextCursor, err
}
