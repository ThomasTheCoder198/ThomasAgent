package apptoken

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const pemTypePrivateKey = "PRIVATE KEY"

// LoadSigningKey never puts key material in its errors; callers log them.
func LoadSigningKey(cfg config.AppConfig, readFile func(string) ([]byte, error)) (ed25519.PrivateKey, error) {
	switch {
	case cfg.SigningKey != "" && cfg.SigningKeyFile != "":
		return nil, errors.ErrAppSigningKeyInvalid
	case cfg.SigningKey != "":
		return parseSigningKey([]byte(cfg.SigningKey))
	case cfg.SigningKeyFile != "":
		raw, err := readFile(cfg.SigningKeyFile)
		if err != nil {
			// The read error names the path and the OS reason, never the file's content.
			return nil, fmt.Errorf("%w: cannot read %s: %w", errors.ErrAppSigningKeyInvalid, cfg.SigningKeyFile, err)
		}
		return parseSigningKey(raw)
	default:
		return nil, errors.ErrAppSigningKeyMissing
	}
}

// PublicKey is one Ed25519 verification key and the kid its tokens carry.
type PublicKey struct {
	ID  string
	Key ed25519.PublicKey
}

const (
	previousKeySeparator = ","
	previousKeyAssign    = "="
)

// ParsePreviousPublicKeys reads "kid=base64std,kid=base64std", the value encoding of ragx's RAG_CORE_PUBLIC_KEYS. A
// blank value means no previous keys; an empty entry or a malformed one is an error (a typo must not silently drop a
// key that tokens in flight still depend on). Only the kid is ever named in an error.
func ParsePreviousPublicKeys(raw string) ([]PublicKey, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	entries := strings.Split(raw, previousKeySeparator)
	keys := make([]PublicKey, 0, len(entries))
	for position, entry := range entries {
		// Cut at the first "=": base64 padding ends with "=" too.
		kid, encoded, found := strings.Cut(strings.TrimSpace(entry), previousKeyAssign)
		kid = strings.TrimSpace(kid)
		if !found || kid == "" {
			return nil, fmt.Errorf("%w: entry %d is not kid=base64", errors.ErrAppPreviousPublicKeysInvalid, position+1)
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if err != nil || len(decoded) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: entry %q is not a base64 32-byte key", errors.ErrAppPreviousPublicKeysInvalid, kid)
		}
		keys = append(keys, PublicKey{ID: kid, Key: ed25519.PublicKey(decoded)})
	}
	return keys, nil
}

func parseSigningKey(raw []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil || block.Type != pemTypePrivateKey {
		return nil, errors.ErrAppSigningKeyInvalid
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.ErrAppSigningKeyInvalid
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.ErrAppSigningKeyInvalid
	}
	return key, nil
}
