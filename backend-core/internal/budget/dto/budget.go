package dto

import (
	"encoding/json"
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

// NullableUSD is a cap in a request body whose key must be present: a number sets it, an explicit null clears it. A
// missing key stays unset, so a body that names only one cap cannot clear the other by accident.
type NullableUSD struct {
	Set   bool
	Value *float64
}

func (n *NullableUSD) UnmarshalJSON(data []byte) error {
	n.Set = true
	return json.Unmarshal(data, &n.Value)
}

// OrgLimitsRequest is the body of PUT /api/v1/orgs/{orgId}/budget. Both keys are required; null clears that cap.
type OrgLimitsRequest struct {
	DailyUSD NullableUSD `json:"dailyUsd"`
	RunUSD   NullableUSD `json:"runUsd"`
}

func (request OrgLimitsRequest) ToOrgLimits() (model.OrgLimits, error) {
	if !request.DailyUSD.Set {
		return model.OrgLimits{}, errors.FieldError(fieldDailyUSD, errors.FieldCodeRequired)
	}
	if !request.RunUSD.Set {
		return model.OrgLimits{}, errors.FieldError(fieldRunUSD, errors.FieldCodeRequired)
	}
	return model.OrgLimits{DailyUSD: request.DailyUSD.Value, RunUSD: request.RunUSD.Value}, nil
}

// OrgStatusResponse is the OrgBudgetStatus of the API: a cap is null while the org has none, and effectiveDailyUsd is
// null when there is no daily cap (then only the platform cap applies).
type OrgStatusResponse struct {
	DailyUSD           *float64  `json:"dailyUsd"`
	RunUSD             *float64  `json:"runUsd"`
	TodayOverrideUSD   *float64  `json:"todayOverrideUsd"`
	EffectiveDailyUSD  *float64  `json:"effectiveDailyUsd"`
	SpentTodayUSD      float64   `json:"spentTodayUsd"`
	UnpricedCallsToday int64     `json:"unpricedCallsToday"`
	ResetsAt           time.Time `json:"resetsAt"`
}

func NewOrgStatusResponse(status model.OrgStatus) OrgStatusResponse {
	return OrgStatusResponse{DailyUSD: status.Limits.DailyUSD, RunUSD: status.Limits.RunUSD, TodayOverrideUSD: status.TodayOverrideUSD,
		EffectiveDailyUSD: status.EffectiveDailyUSD, SpentTodayUSD: status.SpentTodayUSD,
		UnpricedCallsToday: status.UnpricedCallsToday, ResetsAt: status.ResetsAt}
}
