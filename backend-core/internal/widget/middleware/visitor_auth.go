// Package middleware holds the guards of the public widget routes.
package middleware

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const (
	// PathParamKey is the widget key route parameter.
	PathParamKey = "key"

	headerAuthorization = "Authorization"
	bearerScheme        = "Bearer"
)

type claimsKey struct{}

// VisitorAuthenticator is declared here, by its consumer; PublicWidgetService implements it.
type VisitorAuthenticator interface {
	Authenticate(ctx context.Context, key, token string) (model.VisitorClaims, error)
}

// WithClaims stores the verified claims of the request.
func WithClaims(ctx context.Context, claims model.VisitorClaims) context.Context {
	return context.WithValue(ctx, claimsKey{}, claims)
}

// ClaimsFromContext returns the claims VisitorAuth verified.
func ClaimsFromContext(ctx context.Context) (model.VisitorClaims, bool) {
	claims, ok := ctx.Value(claimsKey{}).(model.VisitorClaims)
	return claims, ok
}

// VisitorAuth requires a valid visitor token for the route's widget key (R6). Every refusal is the same
// VISITOR_TOKEN_INVALID, so a caller learns nothing about which check failed. The tenant of the request is the token's.
func VisitorAuth(authenticator VisitorAuthenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := bearerToken(c.GetHeader(headerAuthorization))
		if !ok {
			httpx.Fail(c, errors.ErrVisitorTokenInvalid)
			return
		}
		claims, err := authenticator.Authenticate(c.Request.Context(), c.Param(PathParamKey), token)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		// The visitor in ctx is the owner every conversation query is scoped to (visitorctx), so a route that reads or stops
		// a run reaches only this visitor's own rows.
		ctx := tenant.WithID(WithClaims(c.Request.Context(), claims), claims.TenantID)
		ctx = visitorctx.With(ctx, visitorctx.Visitor{ID: claims.VisitorID, WidgetID: claims.WidgetID, SessionID: claims.SessionID})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func bearerToken(header string) (string, bool) {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, bearerScheme) || token == "" || strings.ContainsAny(token, " \t") {
		return "", false
	}
	return token, true
}
