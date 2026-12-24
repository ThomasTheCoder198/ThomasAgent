package service

import (
	"context"
	"encoding/json"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

const summaryCursorID = "usage"

// Each breakdown advances independently; exhausted groups stay empty while longer groups continue.
func (s *BreakdownServiceImpl) SummaryPage(ctx context.Context, from, to, orgID string, params pagination.Params) (model.Summary, string, error) {
	state, err := summaryPosition(params.Cursor)
	if err != nil {
		return model.Summary{}, "", err
	}
	summary, err := s.usage.Summary(ctx, from, to, orgID)
	if err != nil {
		return model.Summary{}, "", err
	}
	next := map[string]string{}
	summary.ByDay, next[breakdownDays], err = summaryRows(summary.ByDay, params, state, breakdownDays, dayKey)
	if err != nil {
		return model.Summary{}, "", err
	}
	summary.ByModel, next[breakdownModels], err = summaryRows(summary.ByModel, params, state, breakdownModels, modelKey)
	if err != nil {
		return model.Summary{}, "", err
	}
	summary.ByRole, next[breakdownRoles], err = summaryRows(summary.ByRole, params, state, breakdownRoles, roleKey)
	if err != nil {
		return model.Summary{}, "", err
	}
	summary.Tools, next[breakdownTools], err = summaryRows(summary.Tools, params, state, breakdownTools, toolKey)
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
	groups := []string{breakdownDays, breakdownModels, breakdownRoles, breakdownTools}
	var state map[string]string
	if position.ID != summaryCursorID || json.Unmarshal([]byte(position.Key), &state) != nil || len(state) != len(groups) {
		return nil, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	for _, group := range groups {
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
