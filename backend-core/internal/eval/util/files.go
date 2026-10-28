// Package util holds the file helpers of `core eval`: atomic writes, the set and freeze readers and the setup state.
package util

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

const (
	tempPrefixFormat = ".%s.part-"
	reportFileMode   = 0o644
	jsonIndent       = " "
)

// WriteFileAtomic writes to a temp file in the same directory and renames it over path, so a crash never leaves half
// a report. The directory must exist.
func WriteFileAtomic(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), fmt.Sprintf(tempPrefixFormat, filepath.Base(path)))
	if err != nil {
		return fmt.Errorf("eval: create temp file for %s: %w", filepath.Base(path), err)
	}
	name := temp.Name()
	defer os.Remove(name) // a successful rename leaves nothing to remove
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("eval: write %s: %w", filepath.Base(path), err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("eval: close %s: %w", filepath.Base(path), err)
	}
	if err := os.Chmod(name, reportFileMode); err != nil {
		return fmt.Errorf("eval: chmod %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("eval: replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

// WriteJSONAtomic writes v as indented UTF-8 JSON with LF and a trailing newline.
func WriteJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", jsonIndent)
	if err != nil {
		return fmt.Errorf("eval: encode %s: %w", filepath.Base(path), err)
	}
	return WriteFileAtomic(path, append(raw, '\n'))
}

// FileSHA256 is the hex sha256 of a file's bytes.
func FileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("eval: open %s: %w", filepath.Base(path), err)
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", fmt.Errorf("eval: hash %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// ReadSet loads set.jsonl with the loader rules of 6.1-1 and returns the sha256 of the file's bytes.
func ReadSet(path string) ([]model.Item, string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", fmt.Errorf("eval: open set: %w", err)
	}
	defer file.Close()
	items, err := model.ParseSet(file)
	if err != nil {
		return nil, "", fmt.Errorf("eval: %s: %w", filepath.Base(path), err)
	}
	sha, err := FileSHA256(path)
	return items, sha, err
}

// ReadFrozenSetSha256 reads setSha256 from set.frozen.json, the record `ragx eval freeze` wrote.
func ReadFrozenSetSha256(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("eval: read freeze record: %w", err)
	}
	var record struct {
		SetSha256 string `json:"setSha256"`
	}
	if err := json.Unmarshal(raw, &record); err != nil || record.SetSha256 == "" {
		return "", fmt.Errorf("eval: %s is not a freeze record", filepath.Base(path))
	}
	return record.SetSha256, nil
}

// SnapshotStore keeps docs/golden/setup-state.json. A missing file is an empty snapshot (setup re-derives the state
// from the services); a corrupt one is an error, never a silent fresh start.
type SnapshotStore struct{ path string }

func NewSnapshotStore(path string) SnapshotStore { return SnapshotStore{path: path} }

func (s SnapshotStore) Load() (model.SetupSnapshot, error) {
	snapshot := model.SetupSnapshot{KB: map[string]model.SetupState{}, Agent: map[string]model.SetupState{}, Docs: map[string]model.SetupState{}}
	raw, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return snapshot, nil
	}
	if err != nil {
		return model.SetupSnapshot{}, fmt.Errorf("eval: read setup state: %w", err)
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return model.SetupSnapshot{}, fmt.Errorf("eval: setup state is not valid JSON: %w", err)
	}
	return snapshot, nil
}

func (s SnapshotStore) Save(snapshot model.SetupSnapshot) error {
	return WriteJSONAtomic(s.path, snapshot)
}
