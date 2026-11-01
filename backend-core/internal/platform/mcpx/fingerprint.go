package mcpx

import (
	"encoding/json"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/canonicaljson"
)

// Fingerprint hashes the whole tool definition with the same canonical JSON as M3a's InputSHA256.
func Fingerprint(tool Tool) (string, error) {
	raw, err := json.Marshal(tool)
	if err != nil {
		return "", errors.ErrMCPResponseInvalid
	}
	sum, err := canonicaljson.SHA256(json.RawMessage(raw))
	if err != nil {
		return "", errors.ErrMCPResponseInvalid
	}
	return sum, nil
}
