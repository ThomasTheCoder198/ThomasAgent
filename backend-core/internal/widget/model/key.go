package model

import (
	"fmt"
	"io"
	"strings"
)

const (
	// KeyPrefix and KeyRandomLength give the public key format `wk_` + 24 base62 characters (R4).
	KeyPrefix       = "wk_"
	KeyRandomLength = 24

	base62Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	// base62Unbiased is the largest multiple of 62 that fits a byte; a larger byte is skipped so every character is
	// equally likely (a plain modulo would favour the first 8).
	base62Unbiased = 248
	keyReadChunk   = 32
)

// NewPublicKey draws a widget key from random (crypto/rand in production). The key is public: it identifies a widget
// and never authorises anything.
func NewPublicKey(random io.Reader) (string, error) {
	var key strings.Builder
	key.WriteString(KeyPrefix)
	chunk := make([]byte, keyReadChunk)
	for written := 0; written < KeyRandomLength; {
		if _, err := io.ReadFull(random, chunk); err != nil {
			return "", fmt.Errorf("read random bytes for a widget key: %w", err)
		}
		for _, b := range chunk {
			if written == KeyRandomLength {
				break
			}
			if b >= base62Unbiased {
				continue
			}
			key.WriteByte(base62Alphabet[int(b)%len(base62Alphabet)])
			written++
		}
	}
	return key.String(), nil
}

// IsPublicKey reports whether s has the key format; it does not say a widget owns it.
func IsPublicKey(s string) bool {
	random, ok := strings.CutPrefix(s, KeyPrefix)
	if !ok || len(random) != KeyRandomLength {
		return false
	}
	return !strings.ContainsFunc(random, func(r rune) bool { return !strings.ContainsRune(base62Alphabet, r) })
}
