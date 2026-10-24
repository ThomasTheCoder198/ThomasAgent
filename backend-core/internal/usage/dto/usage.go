package dto

import (
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
)

type UsageSummary struct {
	From          time.Time  `json:"from"`
	To            time.Time  `json:"to"`
	TotalCostUSD  float64    `json:"totalCostUsd"`
	UnpricedCalls int64      `json:"unpricedCalls"`
	ByDay         []DayRow   `json:"byDay"`
	ByModel       []ModelRow `json:"byModel"`
	ByRole        []RoleRow  `json:"byRole"`
	Tools         []ToolRow  `json:"toolErrorRate"`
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
	out := UsageSummary{From: summary.From, To: summary.To, TotalCostUSD: summary.TotalCostUSD, UnpricedCalls: summary.UnpricedCalls,
		ByDay: make([]DayRow, 0, len(summary.ByDay)), ByModel: make([]ModelRow, 0, len(summary.ByModel)),
		ByRole: make([]RoleRow, 0, len(summary.ByRole)), Tools: make([]ToolRow, 0, len(summary.Tools))}
	for _, row := range summary.ByDay {
		out.ByDay = append(out.ByDay, DayRow{Day: row.Day, CostUSD: row.CostUSD, InputTokens: row.InputTokens, OutputTokens: row.OutputTokens, Calls: row.Calls})
	}
	for _, row := range summary.ByModel {
		out.ByModel = append(out.ByModel, ModelRow{Provider: row.Provider, ModelRef: row.ModelRef, CostUSD: row.CostUSD, Calls: row.Calls, ErrorCalls: row.ErrorCalls, P95DurationMS: row.P95DurationMS})
	}
	for _, row := range summary.ByRole {
		out.ByRole = append(out.ByRole, RoleRow{Role: row.Role, CostUSD: row.CostUSD, Calls: row.Calls})
	}
	for _, row := range summary.Tools {
		out.Tools = append(out.Tools, ToolRow{Tool: row.Tool, Calls: row.Calls, Errors: row.Errors})
	}
	return out
}
