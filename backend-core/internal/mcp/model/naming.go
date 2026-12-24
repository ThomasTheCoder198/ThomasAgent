package model

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	// ModelNamePrefix starts the model-visible name of every MCP tool.
	ModelNamePrefix    = "mcp_"
	modelNameSeparator = "_"
	// ModelNameMaxLen is the provider limit on a tool name (M3a R9).
	ModelNameMaxLen = 64
	// hashSuffixHexLen is how many hex characters of sha256(original name) disambiguate a cut or colliding name.
	hashSuffixHexLen = 6
)

// sanitizeToolName lower-cases the name, replaces every character outside [a-z0-9_] with "_", collapses runs of "_"
// and trims the ends, so the joined name never has an empty segment.
func sanitizeToolName(name string) string {
	var b strings.Builder
	previousUnderscore := false
	for _, r := range strings.ToLower(name) {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			r = '_'
		}
		if r == '_' {
			if previousUnderscore {
				continue
			}
			previousUnderscore = true
		} else {
			previousUnderscore = false
		}
		b.WriteRune(r)
	}
	return strings.Trim(b.String(), modelNameSeparator)
}

// ModelToolName is the name the model sees for an MCP tool (R3): mcp_<slug>_<tool>. When the sanitized name is empty,
// the joined name is over the provider limit, or it is already in taken, the tool part is cut and suffixed with the
// first 6 hex characters of sha256 of the ORIGINAL name, so two different originals never collide by sanitizing. The
// original name is what core sends in tools/call. taken is read, never mutated: the caller records the result in it.
func ModelToolName(slug, toolName string, taken map[string]bool) string {
	head := ModelNamePrefix + slug + modelNameSeparator
	tool := sanitizeToolName(toolName)
	if full := head + tool; tool != "" && len(full) <= ModelNameMaxLen && !taken[full] {
		return full
	}
	sum := sha256.Sum256([]byte(toolName))
	hash := hex.EncodeToString(sum[:])[:hashSuffixHexLen]
	room := max(ModelNameMaxLen-len(head)-len(modelNameSeparator)-len(hash), 0)
	if len(tool) > room {
		tool = strings.TrimRight(tool[:room], modelNameSeparator)
	}
	if tool == "" {
		return head + hash
	}
	return head + tool + modelNameSeparator + hash
}
