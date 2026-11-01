package model_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
)

func TestModelToolName(t *testing.T) {
	headLen := len("mcp_notes_")
	cases := []struct {
		name, tool string
		taken      map[string]bool
		want       string
		hashed     bool
	}{
		{name: "plain", tool: "search", want: "mcp_notes_search"},
		{name: "upper and punctuation", tool: "Get.Item-By/ID", want: "mcp_notes_get_item_by_id"},
		{name: "collapse runs", tool: "a__b  c", want: "mcp_notes_a_b_c"},
		{name: "trim ends", tool: "_x_", want: "mcp_notes_x"},
		{name: "unicode becomes underscore", tool: "tìm-kiếm", want: "mcp_notes_t_m_ki_m"},
		{name: "all non-ascii falls back to hash", tool: "日本語", hashed: true},
		{name: "empty falls back to hash", tool: "", hashed: true},
		{name: "too long is cut and hashed", tool: strings.Repeat("a", 80), hashed: true},
		{name: "exactly at the limit is kept", tool: strings.Repeat("a", model.ModelNameMaxLen-headLen), want: "mcp_notes_" + strings.Repeat("a", model.ModelNameMaxLen-headLen)},
		{name: "collision is hashed", tool: "Search", taken: map[string]bool{"mcp_notes_search": true}, hashed: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := model.ModelToolName("notes", tc.tool, tc.taken)
			require.LessOrEqual(t, len(got), model.ModelNameMaxLen)
			require.Regexp(t, `^[a-zA-Z0-9_-]{1,64}$`, got)
			require.NotContains(t, got, "__")
			if tc.hashed {
				require.Regexp(t, `^mcp_notes_([a-z0-9_]*_)?[0-9a-f]{6}$`, got)
				return
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestModelToolName_DifferentOriginalsSameSanitizedDoNotCollide(t *testing.T) {
	taken := map[string]bool{}
	first := model.ModelToolName("notes", "Get Item", taken)
	taken[first] = true
	second := model.ModelToolName("notes", "get-item", taken)
	taken[second] = true
	third := model.ModelToolName("notes", "get.item", taken)
	require.Equal(t, "mcp_notes_get_item", first)
	require.NotEqual(t, first, second)
	require.NotEqual(t, second, third)
	require.False(t, taken[third])
}

func TestModelToolName_IsStable(t *testing.T) {
	long := strings.Repeat("x", 90)
	require.Equal(t, model.ModelToolName("notes", long, nil), model.ModelToolName("notes", long, nil))
}
