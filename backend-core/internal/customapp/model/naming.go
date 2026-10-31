package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

const (
	modelNamePrefix    = "app_"
	modelNameSeparator = "_"
)

// ModelToolName is the name the model sees. Slugs contain no "_" (R9), so ParseModelToolName can split it back.
func ModelToolName(appSlug, tool string) string {
	return modelNamePrefix + appSlug + modelNameSeparator + tool
}

// ParseModelToolName splits at the first separator after the prefix.
func ParseModelToolName(name string) (slug, tool string, ok bool) {
	rest, found := strings.CutPrefix(name, modelNamePrefix)
	if !found {
		return "", "", false
	}
	slug, tool, found = strings.Cut(rest, modelNameSeparator)
	if !found || slug == "" || tool == "" {
		return "", "", false
	}
	return slug, tool, true
}

// Fingerprint identifies a tool definition. encoding/json sorts map keys, so InputSchema is canonical.
func Fingerprint(def ToolDef) (string, error) {
	raw, err := json.Marshal(def)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
