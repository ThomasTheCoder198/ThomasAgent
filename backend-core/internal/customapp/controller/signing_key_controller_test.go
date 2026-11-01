package controller_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/controller"
	customappdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

const (
	testRequestID = "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"
	jwksPath      = "/.well-known/jwks.json"
	listPath      = "/api/v1/apps/signing-keys"
)

// newSignerWithPrevious signs with a fresh key under currentKid; previousKid "" means no previous key, otherwise
// the config lists one more fresh key under that kid.
func newSignerWithPrevious(t *testing.T, currentKid, previousKid string) *apptoken.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	cfg := config.AppConfig{SigningKeyID: currentKid, TokenIssuer: "thomas-core", TokenAudience: "ragx", TokenTTL: time.Minute}
	if previousKid != "" {
		pub, _, err := ed25519.GenerateKey(nil)
		require.NoError(t, err)
		cfg.PreviousPublicKeys = previousKid + "=" + base64.StdEncoding.EncodeToString(pub)
	}
	return apptoken.NewAppTokenSigner(key, cfg, func() time.Time { return time.Unix(1791000000, 0) }, func() string { return "jti-0001" })
}

func TestJWKS_ListsCurrentAndPreviousKeys(t *testing.T) {
	signer := newSignerWithPrevious(t, "dev-2", "old-1") // current kid dev-2, previous old-1
	ctrl := controller.NewSigningKeyController(signer, 300*time.Second)
	rec := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(rec)
	ginCtx.Request = httptest.NewRequest(http.MethodGet, "/.well-known/jwks.json", nil)
	ctrl.HandleJWKS(ginCtx)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "public, max-age=300", rec.Header().Get("Cache-Control"))
	require.Equal(t, "application/jwk-set+json", rec.Header().Get("Content-Type"))
	var set struct {
		Keys []map[string]string `json:"keys"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &set))
	require.Len(t, set.Keys, 2)
	require.Equal(t, map[string]string{"kty": "OKP", "crv": "Ed25519", "alg": "EdDSA", "use": "sig", "kid": "dev-2",
		"x": base64.RawURLEncoding.EncodeToString(signer.PublicKeys()[0].Key)}, set.Keys[0])
	require.Equal(t, "old-1", set.Keys[1]["kid"])
	require.NotContains(t, rec.Body.String(), "\"d\"", "never a private component")
}

func TestJWKS_TokenVerifiesWithPublishedKey(t *testing.T) {
	signer := newSignerWithPrevious(t, "dev-2", "")
	issued, err := signer.Issue(apptoken.Claims{OrgID: "org-a", Scope: apptoken.ToolScope("t"), RequestID: testRequestID, Audience: "app-1", Channel: apptoken.ChannelApp})
	require.NoError(t, err)
	key := signer.PublicKeys()[0]
	parsed, err := jwt.Parse(issued.Token, func(tok *jwt.Token) (any, error) {
		require.Equal(t, key.ID, tok.Header["kid"])
		return key.Key, nil
	}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithAudience("app-1"), jwt.WithIssuer("thomas-core"),
		jwt.WithTimeFunc(func() time.Time { return time.Unix(1791000000, 0) }))
	require.NoError(t, err)
	require.True(t, parsed.Valid)
}

func TestJWKS_RotationVerifiesOldAndNewTokensUntilKeyRemoval(t *testing.T) {
	oldPublic, oldPrivate, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	newPublic, newPrivate, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	cfg := config.AppConfig{SigningKeyID: "old-1", TokenIssuer: "thomas-core", TokenAudience: "app-1", TokenTTL: time.Minute}
	now := func() time.Time { return time.Unix(1791000000, 0) }
	newJTI := func() string { return "rotation-jti" }
	claims := apptoken.Claims{OrgID: "org-a", Scope: apptoken.ToolScope("t"), RequestID: testRequestID, Channel: apptoken.ChannelApp}
	oldToken, err := apptoken.NewAppTokenSigner(oldPrivate, cfg, now, newJTI).Issue(claims)
	require.NoError(t, err)

	// Prepublishing gives caches both verification keys while old tokens are still being issued.
	cfg.PreviousPublicKeys = "new-2=" + base64.StdEncoding.EncodeToString(newPublic)
	staged := apptoken.NewAppTokenSigner(oldPrivate, cfg, now, newJTI)
	cfg.SigningKeyID = "new-2"
	cfg.PreviousPublicKeys = "old-1=" + base64.StdEncoding.EncodeToString(oldPublic)
	rotated := apptoken.NewAppTokenSigner(newPrivate, cfg, now, newJTI)
	newToken, err := rotated.Issue(claims)
	require.NoError(t, err)
	cfg.PreviousPublicKeys = ""
	retired := apptoken.NewAppTokenSigner(newPrivate, cfg, now, newJTI)

	for _, tc := range []struct {
		name   string
		signer *apptoken.Signer
		oldOK  bool
	}{
		{"prepublished", staged, true},
		{"rotated", rotated, true},
		{"retired", retired, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(rec)
			ctx.Request = httptest.NewRequest(http.MethodGet, jwksPath, nil)
			controller.NewSigningKeyController(tc.signer, 300*time.Second).HandleJWKS(ctx)
			require.Equal(t, http.StatusOK, rec.Code)
			var set customappdto.JWKS
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &set))
			keys := map[string]ed25519.PublicKey{}
			for _, key := range set.Keys {
				decoded, err := base64.RawURLEncoding.DecodeString(key.X)
				require.NoError(t, err)
				require.Len(t, decoded, ed25519.PublicKeySize)
				keys[key.Kid] = ed25519.PublicKey(decoded)
			}
			verify := func(token string) error {
				_, err := jwt.Parse(token, func(token *jwt.Token) (any, error) {
					return keys[token.Header["kid"].(string)], nil
				}, jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithAudience("app-1"), jwt.WithIssuer("thomas-core"), jwt.WithTimeFunc(now))
				return err
			}
			require.NoError(t, verify(newToken.Token))
			if tc.oldOK {
				require.NoError(t, verify(oldToken.Token))
			} else {
				require.Error(t, verify(oldToken.Token))
			}
		})
	}
}

func TestJWKS_IsRawJSONNotTheDataEnvelope(t *testing.T) {
	ctrl := controller.NewSigningKeyController(newSignerWithPrevious(t, "dev-1", ""), 300*time.Second)
	rec := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(rec)
	ginCtx.Request = httptest.NewRequest(http.MethodGet, jwksPath, nil)
	ctrl.HandleJWKS(ginCtx)

	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body, 1, "RFC 7517: the document is {\"keys\": [...]} and nothing else")
	require.Contains(t, body, "keys")
}

func TestHandleListSigningKeys(t *testing.T) {
	signer := newSignerWithPrevious(t, "dev-2", "old-1")
	ctrl := controller.NewSigningKeyController(signer, 300*time.Second)
	rec := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(rec)
	ginCtx.Request = httptest.NewRequest(http.MethodGet, listPath, nil)
	ctrl.HandleListSigningKeys(ginCtx)

	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Data struct {
			JWKSPath string `json:"jwksPath"`
			Keys     []struct {
				Kid       string `json:"kid"`
				PublicKey string `json:"publicKey"`
				Current   bool   `json:"current"`
			} `json:"keys"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, jwksPath, body.Data.JWKSPath)
	require.Equal(t, controller.JWKSPath, body.Data.JWKSPath, "the Tools page shows the path the route is mounted on")
	published := signer.PublicKeys()
	require.Len(t, body.Data.Keys, 2)
	require.Equal(t, "dev-2", body.Data.Keys[0].Kid)
	require.Equal(t, base64.StdEncoding.EncodeToString(published[0].Key), body.Data.Keys[0].PublicKey, "standard base64, the RAG_CORE_PUBLIC_KEYS encoding")
	require.True(t, body.Data.Keys[0].Current)
	require.Equal(t, "old-1", body.Data.Keys[1].Kid)
	require.Equal(t, base64.StdEncoding.EncodeToString(published[1].Key), body.Data.Keys[1].PublicKey)
	require.False(t, body.Data.Keys[1].Current)
}
