package model

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEffectiveStatus(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	require.Equal(t, StatusActive, Member{Status: StatusActive, InviteExpiresAt: now.Add(-time.Hour)}.EffectiveStatus(now), "an active member never expires")
	require.Equal(t, StatusInvited, Member{Status: StatusInvited, InviteExpiresAt: now.Add(time.Second)}.EffectiveStatus(now))
	require.Equal(t, StatusExpired, Member{Status: StatusInvited, InviteExpiresAt: now}.EffectiveStatus(now), "expiry is exclusive")
	require.Equal(t, StatusExpired, Member{Status: StatusInvited, InviteExpiresAt: now.Add(-time.Second)}.EffectiveStatus(now))
}

func TestNormalizeLocale(t *testing.T) {
	require.Equal(t, LocaleEN, NormalizeLocale("en"))
	require.Equal(t, LocaleVI, NormalizeLocale("vi"))
	require.Equal(t, LocaleVI, NormalizeLocale("fr"))
	require.Equal(t, LocaleVI, NormalizeLocale(""))
}
