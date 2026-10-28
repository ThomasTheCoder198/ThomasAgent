package util_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/util"
)

func TestWriteFileAtomic_ReplacesTheFileAndLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	require.NoError(t, util.WriteFileAtomic(path, []byte("one\n")))
	require.NoError(t, util.WriteFileAtomic(path, []byte("two\n")))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "two\n", string(raw))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "the temp file in the same directory was renamed away")
}

func TestWriteFileAtomic_ACreatedDirectoryIsNotAssumed(t *testing.T) {
	err := util.WriteFileAtomic(filepath.Join(t.TempDir(), "missing", "x.json"), []byte("x"))
	require.Error(t, err)
}

func TestSnapshotStore_AMissingFileIsAnEmptySnapshotAndARoundTripKeepsEverything(t *testing.T) {
	store := util.NewSnapshotStore(filepath.Join(t.TempDir(), "setup-state.json"))
	empty, err := store.Load()
	require.NoError(t, err)
	require.NotNil(t, empty.Docs)
	require.Equal(t, model.SetupState(""), empty.Org)

	saved := model.SetupSnapshot{Org: model.SetupReady, KB: map[string]model.SetupState{"baseline": model.SetupCreated},
		Agent: map[string]model.SetupState{}, Docs: map[string]model.SetupState{"sha": model.SetupFailed}}
	require.NoError(t, store.Save(saved))
	loaded, err := store.Load()
	require.NoError(t, err)
	require.Equal(t, saved, loaded)
}

func TestSnapshotStore_ACorruptFileIsAnErrorNotAFreshStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "setup-state.json")
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o600))
	_, err := util.NewSnapshotStore(path).Load()
	require.Error(t, err)
}

func TestReadSet_ReturnsTheItemsAndTheFileSha256(t *testing.T) {
	path := filepath.Join(t.TempDir(), "set.jsonl")
	body := `{"id":"g-1","lang":"vi","category":"A1","question":"xin chào","expected":[]}` + "\n"
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	items, sha, err := util.ReadSet(path)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Len(t, sha, 64)
	again, err := util.FileSHA256(path)
	require.NoError(t, err)
	require.Equal(t, sha, again)
}

func TestReadFrozenSetSha256_ReadsTheFreezeRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "set.frozen.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"setSha256":"abc123","manifestSha256":"def"}`), 0o600))
	sha, err := util.ReadFrozenSetSha256(path)
	require.NoError(t, err)
	require.Equal(t, "abc123", sha)
	_, err = util.ReadFrozenSetSha256(filepath.Join(t.TempDir(), "absent.json"))
	require.Error(t, err)
}
