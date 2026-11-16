// Package base62 draws unbiased random base62 strings; widget keys, visitor ids and MCP key secrets share it.
package base62

import (
	"io"
	"strings"
)

const (
	alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	// unbiased is the largest multiple of 62 that fits a byte; a larger byte is skipped so every character is equally
	// likely (a plain modulo would favour the first 8).
	unbiased  = 248
	readChunk = 32
)

// Random returns n unbiased base62 characters read from random (crypto/rand in production).
func Random(random io.Reader, n int) (string, error) {
	var out strings.Builder
	chunk := make([]byte, readChunk)
	for written := 0; written < n; {
		if _, err := io.ReadFull(random, chunk); err != nil {
			return "", err
		}
		for _, b := range chunk {
			if written == n {
				break
			}
			if b >= unbiased {
				continue
			}
			out.WriteByte(alphabet[int(b)%len(alphabet)])
			written++
		}
	}
	return out.String(), nil
}

// Is reports whether s is made only of base62 characters (the empty string is).
func Is(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !strings.ContainsRune(alphabet, r) })
}
