package util_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
)

func TestEncodeJSONL_OneCompactLineEachWithLFAndNoEscapedMarkup(t *testing.T) {
	raw, err := util.EncodeJSONL([]model.ExportLine{
		{ID: "c-1", Question: "a < b & c?", History: []model.HistoryTurn{}, Expected: []model.Expected{}},
		{ID: "c-2", Question: "Nghỉ phép", History: []model.HistoryTurn{}, Expected: []model.Expected{}},
	})
	require.NoError(t, err)
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte("\n")), []byte("\n"))
	require.Len(t, lines, 2)
	require.Contains(t, string(lines[0]), "a < b & c?", "no \u003c escapes")
	require.NotContains(t, string(raw), "\r")
	require.False(t, bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), "no BOM")
}

func TestEncodeJSONL_NoCandidatesIsAnEmptyFile(t *testing.T) {
	raw, err := util.EncodeJSONL(nil)
	require.NoError(t, err)
	require.Empty(t, raw)
}
