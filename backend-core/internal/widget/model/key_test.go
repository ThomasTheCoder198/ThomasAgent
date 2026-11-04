package model

import (
	"bytes"
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewPublicKey_FormatAndUniqueness(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		key, err := NewPublicKey(rand.Reader)
		require.NoError(t, err)
		require.True(t, IsPublicKey(key), key)
		require.Len(t, key, len(KeyPrefix)+KeyRandomLength)
		require.False(t, seen[key])
		seen[key] = true
	}
}

func TestIsPublicKey_RejectsMalformed(t *testing.T) {
	for _, bad := range []string{"", "wk_", "wk_short", "xx_000000000000000000000000", "wk_00000000000000000000000-", "wk_0000000000000000000000000"} {
		require.False(t, IsPublicKey(bad), bad)
	}
	require.True(t, IsPublicKey("wk_000000000000000000000000"))
}

func TestNewPublicKey_FailsOnAShortRandomSource(t *testing.T) {
	_, err := NewPublicKey(bytes.NewReader([]byte{1, 2}))
	require.Error(t, err)
}

// A byte at or above the largest multiple of 62 is skipped, so every character is equally likely.
func TestNewPublicKey_SkipsBiasedBytes(t *testing.T) {
	source := bytes.NewReader(append(bytes.Repeat([]byte{255}, 10), bytes.Repeat([]byte{0}, 64)...))
	key, err := NewPublicKey(source)
	require.NoError(t, err)
	require.Equal(t, "wk_000000000000000000000000", key)
}
