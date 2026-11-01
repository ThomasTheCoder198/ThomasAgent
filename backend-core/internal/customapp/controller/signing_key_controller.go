package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	customappdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// JWKSPath is where Apps fetch core's App-token keys (OD-1). It is outside /api/v1 and needs no session.
	JWKSPath = "/.well-known/jwks.json"
	// SigningKeysPath is the session route the Tools page reads.
	SigningKeysPath = "/api/v1/apps/signing-keys"

	contentTypeJWKSet = "application/jwk-set+json"
	// cacheControlPublicMaxAge is the JWKS response's Cache-Control up to the max-age seconds.
	cacheControlPublicMaxAge = "public, max-age=%d"
)

// KeyPublisher is the part of the App-token signer this controller reads.
type KeyPublisher interface {
	PublicKeys() []apptoken.PublicKey
}

// SigningKeyController publishes the public half of core's App-token keys, as RFC 7517 JWKS for Apps and as a list
// for the Tools page.
type SigningKeyController struct {
	keys         KeyPublisher
	cacheControl string
}

// NewSigningKeyController takes the Cache-Control max-age of the JWKS (CORE_APP_JWKS_MAX_AGE, whole seconds).
func NewSigningKeyController(keys KeyPublisher, jwksMaxAge time.Duration) *SigningKeyController {
	return &SigningKeyController{keys: keys, cacheControl: fmt.Sprintf(cacheControlPublicMaxAge, int64(jwksMaxAge/time.Second))}
}

// HandleJWKS answers GET /.well-known/jwks.json with the bare JWK Set: RFC 7517 clients expect {"keys":[…]}, so it is
// not wrapped in the {data} envelope.
func (c *SigningKeyController) HandleJWKS(ctx *gin.Context) {
	body, err := json.Marshal(customappdto.NewJWKS(c.keys.PublicKeys()))
	if err != nil {
		httpx.Fail(ctx, errors.ErrInternalError.WithCause(err))
		return
	}
	ctx.Header(httpx.HeaderCacheControl, c.cacheControl)
	ctx.Data(http.StatusOK, contentTypeJWKSet, body)
}

// HandleListSigningKeys is GET /api/v1/apps/signing-keys: the same keys in standard base64, with the JWKS path, for
// an App author who pins a key instead of fetching the JWKS.
func (c *SigningKeyController) HandleListSigningKeys(ctx *gin.Context) {
	httpx.Success(ctx, http.StatusOK, customappdto.NewSigningKeysResponse(JWKSPath, c.keys.PublicKeys()))
}
