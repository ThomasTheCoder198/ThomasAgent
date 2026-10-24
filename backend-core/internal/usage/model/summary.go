package model

import "time"

// Summary is an aggregate over a half-open UTC interval.
type Summary struct {
	From          time.Time
	To            time.Time
	TotalCostUSD  float64
	UnpricedCalls int64
	ByDay         []DayRow
	ByModel       []ModelRow
	ByRole        []RoleRow
	Tools         []ToolRow
}

type DayRow struct {
	Day          time.Time
	CostUSD      float64
	InputTokens  int64
	OutputTokens int64
	Calls        int64
}
type ModelRow struct {
	Provider      string
	ModelRef      string
	CostUSD       float64
	Calls         int64
	ErrorCalls    int64
	P95DurationMS int64
}
type RoleRow struct {
	Role    string
	CostUSD float64
	Calls   int64
}
type ToolRow struct {
	Tool   string
	Calls  int64
	Errors int64
}
