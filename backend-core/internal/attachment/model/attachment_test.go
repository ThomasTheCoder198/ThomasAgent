package model

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

const contractPath = "../../../../contracts/chat-attachment.json"

// TestExtensions_MatchTheSharedContract is the drift test of ruling R3: core's allowed extensions and URL scheme are
// the ones in contracts/chat-attachment.json, which ragx and the web read too.
func TestExtensions_MatchTheSharedContract(t *testing.T) {
	raw, err := os.ReadFile(contractPath)
	require.NoError(t, err)
	var contract struct {
		Extensions []string `json:"extensions"`
		URLScheme  string   `json:"urlScheme"`
	}
	require.NoError(t, json.Unmarshal(raw, &contract))
	got := Extensions()
	slices.Sort(got)
	want := slices.Clone(contract.Extensions)
	slices.Sort(want)
	require.Equal(t, want, got)
	require.Equal(t, contract.URLScheme, URLScheme)
}

func TestMediaTypeFor(t *testing.T) {
	mediaType, ok := MediaTypeFor("Báo cáo.PDF")
	require.True(t, ok)
	require.Equal(t, "application/pdf", mediaType)
	_, ok = MediaTypeFor("setup.exe")
	require.False(t, ok)
	_, ok = MediaTypeFor("noextension")
	require.False(t, ok)
}
