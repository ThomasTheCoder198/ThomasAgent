package model

import "time"

// UTCDay is the start of the UTC day t falls in, whatever zone t carries: the day every daily cap is counted over (D3).
func UTCDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
