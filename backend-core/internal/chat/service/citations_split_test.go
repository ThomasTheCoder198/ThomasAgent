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
