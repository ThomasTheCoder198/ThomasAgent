// Package canonicaljson hashes a JSON value so that equal values always give equal digests.
package canonicaljson

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// SHA256 returns the hex SHA-256 of value's canonical JSON: object keys sorted and numbers kept exactly as sent, so a
// float or a large integer is never rewritten before hashing. Callers map the error to their own catalog code.
func SHA256(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(decoded) // map keys come out sorted
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
