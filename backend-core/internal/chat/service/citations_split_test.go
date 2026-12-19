package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSplitSentences_KeepsTrailingCitationMarkers(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"full stop", "The code is TANGERINE-NINE.[1] The Osprey team lead is Priya Raman.[2]", []string{"The code is TANGERINE-NINE.[1]", " The Osprey team lead is Priya Raman.[2]"}},
		{"question", "Ready?[2] Next.[1]", []string{"Ready?[2]", " Next.[1]"}},
		{"exclamation", "Ready![3] Next.[1]", []string{"Ready![3]", " Next.[1]"}},
		{"stacked", "Ready.[1][2] Next.[3]", []string{"Ready.[1][2]", " Next.[3]"}},
		{"final marker", "Ready.[1]", []string{"Ready.[1]"}},
		{"block markers", "Ready.[1.2][2.3] Next.[3]", []string{"Ready.[1.2][2.3]", " Next.[3]"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, splitSentences(tc.text)) })
	}
}

func TestSplitSentences_KeepsEllipsisThatDoesNotEndASentence(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string
	}{
		{"ellipsis inside parentheses", "Kết quả (kèm …tên file…), agent dùng nó. Tiếp.", []string{"Kết quả (kèm …tên file…), agent dùng nó.", " Tiếp."}},
		{"ellipsis before a space inside parentheses", "Kết quả (a … b) dùng nó. Tiếp.", []string{"Kết quả (a … b) dùng nó.", " Tiếp."}},
		{"three dots inside parentheses", "Kết quả (a... b) dùng nó. Tiếp.", []string{"Kết quả (a... b) dùng nó.", " Tiếp."}},
		{"ellipsis before a word", "Chờ…xong rồi. Tiếp.", []string{"Chờ…xong rồi.", " Tiếp."}},
		{"ellipsis ends a sentence", "Chờ… Tiếp.[1]", []string{"Chờ…", " Tiếp.[1]"}},
		{"ellipsis then marker", "Chờ…[1] Tiếp.", []string{"Chờ…[1]", " Tiếp."}},
		{"three dots end a sentence", "Chờ... Tiếp.", []string{"Chờ...", " Tiếp."}},
		{"parentheses closed before the ellipsis", "Chờ (một lát) … Tiếp.", []string{"Chờ (một lát) …", " Tiếp."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, splitSentences(tc.text)) })
	}
}
