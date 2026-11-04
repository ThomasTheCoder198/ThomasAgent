package pagination

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFromSlice_UsesStableKeysetAcrossInsertions(t *testing.T) {
	position := func(value string) Position { return Position{Key: value, ID: value} }
	first, err := FromSlice([]string{"c", "a", "b"}, Params{Limit: 2}, position)
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b"}, first.Items)
	last, err := FromSlice([]string{"a", "aa", "b", "c"}, Params{Cursor: first.NextCursor, Limit: 2}, position)
	require.NoError(t, err)
	require.Equal(t, []string{"c"}, last.Items)
	require.Empty(t, last.NextCursor)
	_, err = FromSlice([]string{}, Params{Cursor: "!!!", Limit: 2}, position)
	require.Error(t, err)
}
