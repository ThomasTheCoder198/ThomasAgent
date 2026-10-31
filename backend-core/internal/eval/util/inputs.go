package util

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
)

const (
	toggleSeparator = ","
	toggleAssign    = "="
	idSeparator     = ","
)

// ParseToggles reads `--toggles K=V,K2=V2`. The runner cannot see the server's environment, so the report records
// exactly what the coordinator says was set, verbatim.
func ParseToggles(raw string) (map[string]string, error) {
	toggles := map[string]string{}
	if strings.TrimSpace(raw) == "" {
		return toggles, nil
	}
	for _, entry := range strings.Split(raw, toggleSeparator) {
		key, value, ok := strings.Cut(strings.TrimSpace(entry), toggleAssign)
		if !ok || key == "" {
			return nil, fmt.Errorf("eval: toggle %q is not KEY=VALUE", entry)
		}
		toggles[key] = value
	}
	return toggles, nil
}

// ParseIDs reads `--ids g-1,g-2`: the items a subset run asks. An empty value is no subset; an empty or repeated entry
// is a typo, so it is refused.
func ParseIDs(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var ids []string
	for _, entry := range strings.Split(raw, idSeparator) {
		id := strings.TrimSpace(entry)
		if id == "" || slices.Contains(ids, id) {
			return nil, fmt.Errorf("eval: --ids entry %q is empty or repeated", entry)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// SelectItems keeps the items whose id is in ids, in set order. No ids keeps the whole set; an id the set lacks is
// refused, so a typo cannot silently shrink a paid run.
func SelectItems(items []model.Item, ids []string) ([]model.Item, error) {
	if len(ids) == 0 {
		return items, nil
	}
	known := make(map[string]bool, len(items))
	for _, item := range items {
		known[item.ID] = true
	}
	for _, id := range ids {
		if !known[id] {
			return nil, fmt.Errorf("eval: --ids names %q, which is not in the set", id)
		}
	}
	return slices.DeleteFunc(slices.Clone(items), func(item model.Item) bool { return !slices.Contains(ids, item.ID) }), nil
}

// ReadMeasures copies the `measures` block of the paired retrieval report (index R19). A report of another set, or
// one without the block, is refused: core reads the file and never calls ragx.
func ReadMeasures(path, setSha256 string) (json.RawMessage, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("eval: read retrieval report: %w", err)
	}
	var report struct {
		Kind       string          `json:"kind"`
		Incomplete bool            `json:"incomplete"`
		SetSha256  string          `json:"setSha256"`
		Measures   json.RawMessage `json:"measures"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, fmt.Errorf("eval: %s is not a report: %w", filepath.Base(path), err)
	}
	if report.SetSha256 != setSha256 {
		return nil, fmt.Errorf("eval: %s has another setSha256 than the set being run", filepath.Base(path))
	}
	if report.Incomplete {
		return nil, fmt.Errorf("eval: %s is incomplete", filepath.Base(path))
	}
	if report.Kind != model.ReportKindRetrieval {
		return nil, fmt.Errorf("eval: %s is not a retrieval report", filepath.Base(path))
	}
	if len(report.Measures) == 0 {
		return nil, fmt.Errorf("eval: %s has no measures block", filepath.Base(path))
	}
	return report.Measures, nil
}

// ReadManifest lists docs/golden/manifest.json with the stored binary of each document (`sources/<sha256>.<ext>`)
// and re-hashes every binary: a file that changed since the manifest was written is refused before any upload.
func ReadManifest(manifestPath, sourcesDir string) ([]model.Document, error) {
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("eval: read manifest: %w", err)
	}
	var manifest struct {
		Documents []struct {
			File   string `json:"file"`
			SHA256 string `json:"sha256"`
			Pages  int    `json:"pages"`
		} `json:"documents"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("eval: %s is not a manifest: %w", filepath.Base(manifestPath), err)
	}
	docs := make([]model.Document, 0, len(manifest.Documents))
	for _, entry := range manifest.Documents {
		path := filepath.Join(sourcesDir, entry.SHA256+filepath.Ext(entry.File))
		actual, err := FileSHA256(path)
		if err != nil {
			return nil, err
		}
		if actual != entry.SHA256 {
			return nil, fmt.Errorf("eval: %s changed since the manifest was written", entry.File)
		}
		docs = append(docs, model.Document{File: entry.File, SHA256: entry.SHA256, Pages: entry.Pages, Path: path})
	}
	return docs, nil
}
