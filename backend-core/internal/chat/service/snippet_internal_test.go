package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnippet_CutsOnAWordBoundaryWithAnEllipsis(t *testing.T) {
	blocks := []evidenceBlock{{Text: "Hoàn tiền trong"}, {Text: "7 ngày làm việc"}}
	for _, tc := range []struct {
		name string
		max  int
		want string
	}{
		{"fits whole", 100, "Hoàn tiền trong 7 ngày làm việc"},
		{"exact length keeps all", 31, "Hoàn tiền trong 7 ngày làm việc"},
		{"cut mid word falls back to the last space", 20, "Hoàn tiền trong 7…"},
		{"a single long word is hard cut", 4, "Hoàn…"},
		{"no limit configured keeps all", 0, "Hoàn tiền trong 7 ngày làm việc"},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, snippetOf(blocks, tc.max)) })
	}
	require.Empty(t, snippetOf(nil, 10))
}

// A section key and a chunk key share the run-wide counter; a parked run's snapshot keeps both, so a continuation
// re-reading the same section keeps its number and the next new source goes on after the last one.
func TestSourceRegistry_SnapshotRestoreKeepsSectionAndChunkNumbers(t *testing.T) {
	first := newSourceRegistry()
	chunk, _ := first.number("chunk-a")
	section, isNew := first.number(sectionKeyPrefix + "node-1")
	require.True(t, isNew)
	first.remember(section, []evidenceBlock{{Label: "[2.1]", Text: "x"}})
	raw, next, err := first.snapshot()
	require.NoError(t, err)

	second := newSourceRegistry()
	require.NoError(t, second.restore(raw, next))
	again, isNew := second.number(sectionKeyPrefix + "node-1")
	require.False(t, isNew)
	require.Equal(t, section, again)
	same, _ := second.number("chunk-a")
	require.Equal(t, chunk, same)
	fresh, isNew := second.number("chunk-b")
	require.True(t, isNew)
	require.Equal(t, 3, fresh)
	require.Equal(t, []evidenceBlock{{Label: "[2.1]", Text: "x"}}, second.evidence(section))
}
