package util_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
)

func TestParseThresholds_ReadsAListInOrder(t *testing.T) {
	got, err := util.ParseThresholds("0.5, 0.55,0.95,1,0")
	require.NoError(t, err)
	require.Equal(t, []float64{0.5, 0.55, 0.95, 1, 0}, got)
}

func TestParseThresholds_RefusesEmptyMalformedAndOutOfRange(t *testing.T) {
	for _, raw := range []string{"", "  ", "0.5,,0.6", "abc", "0.5,1.01", "-0.1", "NaN"} {
		_, err := util.ParseThresholds(raw)
		require.Error(t, err, raw)
	}
}

func TestReadPairs_ReadsClaimAndEvidenceLinesAndNamesABrokenLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairs.jsonl")
	require.NoError(t, os.WriteFile(path, []byte("{\"claim\":\"a\",\"evidence\":\"b\"}\n\n{\"claim\":\"c\",\"evidence\":\"d\"}\n"), 0o600))
	pairs, err := util.ReadPairs(path)
	require.NoError(t, err)
	require.Equal(t, []model.Pair{{Claim: "a", Evidence: "b"}, {Claim: "c", Evidence: "d"}}, pairs)

	require.NoError(t, os.WriteFile(path, []byte("{\"claim\":\"a\",\"evidence\":\"b\"}\n{\"claim\":\"\",\"evidence\":\"x\"}\n"), 0o600))
	_, err = util.ReadPairs(path)
	require.ErrorContains(t, err, "line 2")
}

func TestReadPairs_AnEmptyFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairs.jsonl")
	require.NoError(t, os.WriteFile(path, nil, 0o600))
	_, err := util.ReadPairs(path)
	require.Error(t, err)
}

func TestWritePairsAtomic_RoundTripsJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairs.jsonl")
	want := []model.Pair{{Claim: "claim\nwith newline", Evidence: "evidence"}}
	require.NoError(t, util.WritePairsAtomic(path, want))
	got, err := util.ReadPairs(path)
	require.NoError(t, err)
	require.Equal(t, want, got)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "\r")
}
