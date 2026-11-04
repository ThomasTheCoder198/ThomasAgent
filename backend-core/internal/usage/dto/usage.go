package dto

import (
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

type UsageSummary struct {
	ByDay         []DayRow   `json:"byDay"`
	ByModel       []ModelRow `json:"byModel"`
	ByRole        []RoleRow  `json:"byRole"`
	Tools         []ToolRow  `json:"toolErrorRate"`
	From          time.Time  `json:"from"`
	To            time.Time  `json:"to"`
	TotalCostUSD  float64    `json:"totalCostUsd"`
	UnpricedCalls int64      `json:"unpricedCalls"`
}
type DayRow struct {
	Day          time.Time `json:"day"`
	CostUSD      float64   `json:"costUsd"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	Calls        int64     `json:"calls"`
}
type ModelRow struct {
	Provider      string  `json:"provider"`
	ModelRef      string  `json:"modelRef"`
	CostUSD       float64 `json:"costUsd"`
	Calls         int64   `json:"calls"`
	ErrorCalls    int64   `json:"errorCalls"`
	P95DurationMS int64   `json:"p95DurationMs"`
}
type RoleRow struct {
	Role    string  `json:"role"`
	CostUSD float64 `json:"costUsd"`
	Calls   int64   `json:"calls"`
}
type ToolRow struct {
	Tool   string `json:"tool"`
	Calls  int64  `json:"calls"`
	Errors int64  `json:"errors"`
}

func NewUsageSummary(summary model.Summary) UsageSummary {
	return UsageSummary{From: summary.From, To: summary.To, TotalCostUSD: summary.TotalCostUSD, UnpricedCalls: summary.UnpricedCalls, ByDay: NewDays(summary.ByDay), ByModel: NewModels(summary.ByModel), ByRole: NewRoles(summary.ByRole), Tools: NewTools(summary.Tools)}
}
func NewDays(rows []model.DayRow) []DayRow {
	result := make([]DayRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, DayRow(row))
	}
	return result
}
func NewModels(rows []model.ModelRow) []ModelRow {
	result := make([]ModelRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, ModelRow(row))
	}
	return result
}
func NewRoles(rows []model.RoleRow) []RoleRow {
	result := make([]RoleRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, RoleRow(row))
	}
	return result
}
func NewTools(rows []model.ToolRow) []ToolRow {
	result := make([]ToolRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, ToolRow(row))
	}
	return result
}
