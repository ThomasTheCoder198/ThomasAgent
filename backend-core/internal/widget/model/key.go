package model

import (
	"fmt"
	"io"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/base62"
)

const (
	// KeyPrefix and KeyRandomLength give the public key format `wk_` + 24 base62 characters (R4).
	KeyPrefix       = "wk_"
	KeyRandomLength = 24
)

// NewPublicKey draws a widget key from random (crypto/rand in production). The key is public: it identifies a widget
// and never authorises anything.
func NewPublicKey(random io.Reader) (string, error) {
	suffix, err := base62.Random(random, KeyRandomLength)
	if err != nil {
		return "", fmt.Errorf("read random bytes for a widget key: %w", err)
	}
	return KeyPrefix + suffix, nil
}

// IsPublicKey reports whether s has the key format; it does not say a widget owns it.
func IsPublicKey(s string) bool {
	random, ok := strings.CutPrefix(s, KeyPrefix)
	if !ok || len(random) != KeyRandomLength {
		return false
	}
	return base62.Is(random)
}
