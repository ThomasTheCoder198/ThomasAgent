package dto

import (
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const (
	fieldDailyUSD = "dailyUsd"
	fieldRunUSD   = "runUsd"
)

// LimitsRequest is the body of PUT /api/v1/budget. Both caps are required: the pointers tell a missing field from 0.
type LimitsRequest struct {
	DailyUSD *float64 `json:"dailyUsd"`
	RunUSD   *float64 `json:"runUsd"`
}

func (request LimitsRequest) ToLimits() (model.Limits, error) {
	if request.DailyUSD == nil {
		return model.Limits{}, errors.FieldError(fieldDailyUSD, errors.FieldCodeRequired)
	}
	if request.RunUSD == nil {
		return model.Limits{}, errors.FieldError(fieldRunUSD, errors.FieldCodeRequired)
	}
	return model.Limits{DailyUSD: *request.DailyUSD, RunUSD: *request.RunUSD}, nil
}

// RaiseRequest is the body of POST /api/v1/budget/raise-today.
type RaiseRequest struct {
	DailyUSD *float64 `json:"dailyUsd"`
}

func (request RaiseRequest) ToDailyUSD() (float64, error) {
	if request.DailyUSD == nil {
		return 0, errors.FieldError(fieldDailyUSD, errors.FieldCodeRequired)
	}
	return *request.DailyUSD, nil
}

// StatusResponse is the BudgetStatus of the API; todayOverrideUsd is null when nothing was raised today.
type StatusResponse struct {
	DailyUSD           float64   `json:"dailyUsd"`
	RunUSD             float64   `json:"runUsd"`
	TodayOverrideUSD   *float64  `json:"todayOverrideUsd"`
	EffectiveDailyUSD  float64   `json:"effectiveDailyUsd"`
	SpentTodayUSD      float64   `json:"spentTodayUsd"`
	UnpricedCallsToday int64     `json:"unpricedCallsToday"`
	ResetsAt           time.Time `json:"resetsAt"`
}

func NewStatusResponse(status model.Status) StatusResponse {
	return StatusResponse{DailyUSD: status.DailyUSD, RunUSD: status.RunUSD, TodayOverrideUSD: status.TodayOverrideUSD,
		EffectiveDailyUSD: status.EffectiveDailyUSD, SpentTodayUSD: status.SpentTodayUSD,
		UnpricedCallsToday: status.UnpricedCallsToday, ResetsAt: status.ResetsAt}
}
