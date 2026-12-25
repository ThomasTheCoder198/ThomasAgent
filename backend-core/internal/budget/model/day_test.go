package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUTCDay_IgnoresTheZoneOfTheClock(t *testing.T) {
	// 06:30 on the 2nd in Ho Chi Minh City is still the 1st in UTC.
	local := time.Date(2026, 1, 2, 6, 30, 0, 0, time.FixedZone("ICT", 7*60*60))

	require.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), UTCDay(local))
}
