package model_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
)

func TestOAuthToken_NeedsRefreshNeverFiresOnEveryRequestForAShortLifetime(t *testing.T) {
	issued := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	expires := issued.Add(60 * time.Second)
	token := model.OAuthToken{ExpiresAt: &expires, UpdatedAt: issued}
	skew := 60 * time.Second // a skew as long as the whole lifetime

	require.False(t, token.NeedsRefresh(issued, skew), "a token just issued is not refreshed at once")
	require.False(t, token.NeedsRefresh(issued.Add(20*time.Second), skew))
	require.True(t, token.NeedsRefresh(issued.Add(40*time.Second), skew), "the second half of the lifetime refreshes")
}

func TestOAuthToken_NeedsRefreshUsesTheFullSkewForALongLifetime(t *testing.T) {
	issued := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	expires := issued.Add(time.Hour)
	token := model.OAuthToken{ExpiresAt: &expires, UpdatedAt: issued}

	require.False(t, token.NeedsRefresh(expires.Add(-61*time.Second), time.Minute))
	require.True(t, token.NeedsRefresh(expires.Add(-59*time.Second), time.Minute))
}
