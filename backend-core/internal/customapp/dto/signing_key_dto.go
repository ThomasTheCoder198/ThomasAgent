package dto

import (
	"encoding/base64"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
)

// SigningKeyResponse is one public key as the Tools page shows it: PublicKey is standard base64 of the 32 raw bytes,
// the value an App operator pins and ragx's RAG_CORE_PUBLIC_KEYS takes.
type SigningKeyResponse struct {
	Kid       string `json:"kid"`
	PublicKey string `json:"publicKey"`
	Current   bool   `json:"current"`
}

// SigningKeysResponse is the body of GET /api/v1/apps/signing-keys.
type SigningKeysResponse struct {
	JWKSPath string               `json:"jwksPath"`
	Keys     []SigningKeyResponse `json:"keys"`
}

// NewSigningKeysResponse marks the first key current (PublicKeys lists the current key first).
func NewSigningKeysResponse(jwksPath string, keys []apptoken.PublicKey) SigningKeysResponse {
	out := SigningKeysResponse{JWKSPath: jwksPath, Keys: make([]SigningKeyResponse, 0, len(keys))}
	for position, key := range keys {
		out.Keys = append(out.Keys, SigningKeyResponse{
			Kid: key.ID, PublicKey: base64.StdEncoding.EncodeToString(key.Key), Current: position == 0,
		})
	}
	return out
}

// JWK is one RFC 8037 OKP key of the public JWKS.
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
}

// JWKS is the RFC 7517 document served at /.well-known/jwks.json (no {data} envelope).
type JWKS struct {
	Keys []JWK `json:"keys"`
}

const (
	jwkKeyType   = "OKP"
	jwkCurve     = "Ed25519"
	jwkAlgorithm = "EdDSA"
	jwkUse       = "sig"
)

// NewJWKS publishes only public keys: apptoken.PublicKey has no private component to leak.
func NewJWKS(keys []apptoken.PublicKey) JWKS {
	set := JWKS{Keys: make([]JWK, 0, len(keys))}
	for _, key := range keys {
		set.Keys = append(set.Keys, JWK{
			Kty: jwkKeyType, Crv: jwkCurve, X: base64.RawURLEncoding.EncodeToString(key.Key),
			Kid: key.ID, Alg: jwkAlgorithm, Use: jwkUse,
		})
	}
	return set
}
