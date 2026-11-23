package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSplitPages_CutsAtMarkersAndKeepsPreambleAndUnmarkedText(t *testing.T) {
	pages := splitPages("Lời mở đầu\n\n[trang 1]\n\nMột\n\n[trang 2]\n\nHai\n")
	require.Len(t, pages, 3)
	require.Equal(t, attachmentPage{text: "Lời mở đầu"}, pages[0])
	require.Equal(t, "trang 1", pages[1].label)
	require.Equal(t, 1, *pages[1].number)
	require.Equal(t, "Một", pages[1].text)
	require.Equal(t, 2, *pages[2].number)
	require.Equal(t, "Hai", pages[2].text)

	sheets := splitPages("[sheet Q1]\n\nA | B\n\n[sheet Tổng hợp]\n\nC")
	require.Len(t, sheets, 2)
	require.Equal(t, "sheet Q1", sheets[0].label)
	require.Nil(t, sheets[0].number, "a sheet has no page number")
	require.Equal(t, "sheet Tổng hợp", sheets[1].label)

	plain := splitPages("  chỉ là văn bản  ")
	require.Equal(t, []attachmentPage{{text: "chỉ là văn bản"}}, plain)

	require.Equal(t, []attachmentPage{{text: ""}}, splitPages(""), "an empty file is one empty page, never none")
	inline := splitPages("Có [trang 9] giữa dòng\n[trang 2]\nX")
	require.Len(t, inline, 2, "only a marker on its own line cuts")
}
