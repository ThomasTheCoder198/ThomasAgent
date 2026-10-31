package util_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
)

func TestParseToggles_ReadsKeyValuePairsVerbatim(t *testing.T) {
	toggles, err := util.ParseToggles("CORE_CHAT_PROMPT_CACHE_ENABLED=true, CORE_X=a=b")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"CORE_CHAT_PROMPT_CACHE_ENABLED": "true", "CORE_X": "a=b"}, toggles)
	empty, err := util.ParseToggles("")
	require.NoError(t, err)
	require.Empty(t, empty)
	require.NotNil(t, empty, "the report carries {} not null")
}

func TestParseToggles_AnEntryWithoutAKeyOrAnEqualsSignIsRefused(t *testing.T) {
	for _, raw := range []string{"NOEQUALS", "=value", "A=1,,B=2"} {
		_, err := util.ParseToggles(raw)
		require.Error(t, err, raw)
	}
}

func TestParseIDs_SplitsATrimmedListAndRefusesEmptyAndRepeatedEntries(t *testing.T) {
	ids, err := util.ParseIDs("g-3, g-1")
	require.NoError(t, err)
	require.Equal(t, []string{"g-3", "g-1"}, ids)
	none, err := util.ParseIDs("  ")
	require.NoError(t, err)
	require.Empty(t, none, "no --ids means the whole set")
	for _, raw := range []string{"g-1,,g-2", "g-1,g-1"} {
		_, err := util.ParseIDs(raw)
		require.Error(t, err, raw)
	}
}

func TestSelectItems_KeepsTheSetOrderAndRefusesAnUnknownID(t *testing.T) {
	items := []model.Item{{ID: "g-1"}, {ID: "g-2"}, {ID: "g-3"}}
	picked, err := util.SelectItems(items, []string{"g-3", "g-1"})
	require.NoError(t, err)
	require.Equal(t, []model.Item{{ID: "g-1"}, {ID: "g-3"}}, picked, "set order, not the order of the flag")
	all, err := util.SelectItems(items, nil)
	require.NoError(t, err)
	require.Equal(t, items, all)
	_, err = util.SelectItems(items, []string{"g-1", "g-9"})
	require.ErrorContains(t, err, "g-9")
}

func TestReadMeasures_CopiesTheMeasuresBlockOfAPairedRetrievalReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "label-retrieval.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"kind":"retrieval","setSha256":"abc","measures":{"parseCostUsdPerPage":{"value":0.01,"unit":"usd/page","n":3,"ids":["x"],"unpriced":0}}}`), 0o600))
	raw, err := util.ReadMeasures(path, "abc")
	require.NoError(t, err)
	require.JSONEq(t, `{"parseCostUsdPerPage":{"value":0.01,"unit":"usd/page","n":3,"ids":["x"],"unpriced":0}}`, string(raw))
}

func TestReadMeasures_AReportOfAnotherSetIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "label-retrieval.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"kind":"retrieval","setSha256":"other","measures":{}}`), 0o600))
	_, err := util.ReadMeasures(path, "abc")
	require.ErrorContains(t, err, "setSha256")
}

func TestReadMeasures_AReportWithoutMeasuresIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "label-retrieval.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"kind":"retrieval","setSha256":"abc"}`), 0o600))
	_, err := util.ReadMeasures(path, "abc")
	require.ErrorContains(t, err, "measures")
}

func TestReadMeasures_RefusesAnIncompleteRetrievalReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "retrieval.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"kind":"retrieval","setSha256":"abc","incomplete":true,"measures":{"parseCostUsdPerPage":{"value":0.01}}}`), 0o600))
	_, err := util.ReadMeasures(path, "abc")
	require.ErrorContains(t, err, "incomplete")
}

func writeSource(t *testing.T, dir, name string, content []byte) string {
	t.Helper()
	sum := sha256.Sum256(content)
	sha := hex.EncodeToString(sum[:])
	require.NoError(t, os.WriteFile(filepath.Join(dir, sha+filepath.Ext(name)), content, 0o600))
	return sha
}

func TestReadManifest_ListsDocumentsWithTheirStoredPathAndVerifiesTheBytes(t *testing.T) {
	dir := t.TempDir()
	sources := filepath.Join(dir, "sources")
	require.NoError(t, os.Mkdir(sources, 0o700))
	sha := writeSource(t, sources, "hop-dong.pdf", []byte("%PDF-1"))
	manifest := filepath.Join(dir, "manifest.json")
	require.NoError(t, os.WriteFile(manifest, []byte(`{"version":1,"documents":[{"file":"hop-dong.pdf","sha256":"`+sha+`","format":"pdf","pages":6}]}`), 0o600))
	docs, err := util.ReadManifest(manifest, sources)
	require.NoError(t, err)
	require.Equal(t, []model.Document{{File: "hop-dong.pdf", SHA256: sha, Pages: 6, Path: filepath.Join(sources, sha+".pdf")}}, docs)
}

func TestReadManifest_ABinaryThatChangedSinceTheManifestIsRefusedBeforeAnyUpload(t *testing.T) {
	dir := t.TempDir()
	sources := filepath.Join(dir, "sources")
	require.NoError(t, os.Mkdir(sources, 0o700))
	sha := writeSource(t, sources, "a.pdf", []byte("original"))
	require.NoError(t, os.WriteFile(filepath.Join(sources, sha+".pdf"), []byte("hostile replacement"), 0o600))
	manifest := filepath.Join(dir, "manifest.json")
	require.NoError(t, os.WriteFile(manifest, []byte(`{"version":1,"documents":[{"file":"a.pdf","sha256":"`+sha+`","format":"pdf","pages":1}]}`), 0o600))
	_, err := util.ReadManifest(manifest, sources)
	require.ErrorContains(t, err, "changed")
}
