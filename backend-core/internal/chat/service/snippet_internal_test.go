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
