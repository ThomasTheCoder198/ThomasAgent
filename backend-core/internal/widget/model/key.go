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
	suffix, err := randomBase62(random, KeyRandomLength)
	if err != nil {
		return "", fmt.Errorf("read random bytes for a widget key: %w", err)
	}
	return KeyPrefix + suffix, nil
}

// randomBase62 returns n unbiased base62 characters read from random.
func randomBase62(random io.Reader, n int) (string, error) {
	var out strings.Builder
	chunk := make([]byte, keyReadChunk)
	for written := 0; written < n; {
		if _, err := io.ReadFull(random, chunk); err != nil {
			return "", err
		}
		for _, b := range chunk {
			if written == n {
				break
			}
			if b >= base62Unbiased {
				continue
			}
			out.WriteByte(base62Alphabet[int(b)%len(base62Alphabet)])
			written++
		}
	}
	return out.String(), nil
}

// IsPublicKey reports whether s has the key format; it does not say a widget owns it.
func IsPublicKey(s string) bool {
	random, ok := strings.CutPrefix(s, KeyPrefix)
	if !ok || len(random) != KeyRandomLength {
		return false
	}
	return !strings.ContainsFunc(random, func(r rune) bool { return !strings.ContainsRune(base62Alphabet, r) })
}
