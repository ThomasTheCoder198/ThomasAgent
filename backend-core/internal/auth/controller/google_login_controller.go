package controller

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

// Public routes of member sign-in. The two Google routes are browser navigations, so every outcome is a redirect.
const (
	ProvidersPath            = "/api/v1/auth/providers"
	GoogleStartPath          = "/api/v1/auth/google/start"
	GoogleCallbackPath       = "/api/v1/auth/google/callback"
	loginPagePath            = "/login"
	loginErrorQuery          = "error"
	landingPagePath          = "/"
	googleStateQuery         = "state"
	googleCodeQuery          = "code"
	loginRedirectLogEvent    = "auth.google_login.redirect"
	headerReferrerPolicy     = "Referrer-Policy"
	referrerPolicyNoReferrer = "no-referrer"
)

// HandleProviders tells the login page whether to show the Google button.
func (c *AuthController) HandleProviders(ctx *gin.Context) {
	ctx.Writer.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
	httpx.Success(ctx, http.StatusOK, dto.ProvidersResponse{Google: c.authService.GoogleLoginEnabled()})
}

// HandleGoogleStart sends the browser to Google and sets the nonce cookie that the callback must present.
func (c *AuthController) HandleGoogleStart(ctx *gin.Context) {
	ctx.Writer.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
	redirectURL, nonce, err := c.authService.StartGoogleLogin(ctx.Request.Context())
	if err != nil {
		c.redirectToLogin(ctx, err)
		return
	}
	util.SetLoginNonceCookie(ctx.Writer, nonce, c.stateTTL, c.cookieSecure)
	ctx.Redirect(http.StatusFound, redirectURL)
}

// HandleGoogleCallback runs behind the IP budget of the login limiter. The nonce cookie is cleared on every outcome.
func (c *AuthController) HandleGoogleCallback(ctx *gin.Context) {
	res, req := ctx.Writer, ctx.Request
	res.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
	// The URL carries the one-time code; keep it out of the Referer of whatever page follows.
	res.Header().Set(headerReferrerPolicy, referrerPolicyNoReferrer)
	nonce, _ := req.Cookie(util.LoginNonceCookie)
	util.ClearLoginNonceCookie(res, c.cookieSecure)
	if err := c.limiter.CheckIP(req.Context(), c.clientIP(req)); err != nil {
		c.redirectToLogin(ctx, err)
		return
	}
	nonceValue := ""
	if nonce != nil {
		nonceValue = nonce.Value
	}
	// Google's own refusal (?error=access_denied) arrives without a code; the service still spends the state.
	_, issued, err := c.authService.CompleteGoogleLogin(req.Context(), req.URL.Query().Get(googleStateQuery), req.URL.Query().Get(googleCodeQuery), nonceValue)
	if err != nil {
		c.redirectToLogin(ctx, err)
		return
	}
	util.SetSessionCookies(res, issued, c.cookieSecure)
	ctx.Redirect(http.StatusFound, c.webURL+landingPagePath)
}

// redirectToLogin answers with the catalog code only; a 5xx hides its cause behind INTERNAL_ERROR, like the JSON routes.
func (c *AuthController) redirectToLogin(ctx *gin.Context, err error) {
	appErr := errors.ToAppError(err)
	code := string(appErr.Code)
	if appErr.HTTPStatus() >= http.StatusInternalServerError {
		code = string(errors.CodeInternalError)
		if c.log != nil {
			c.log.ErrorContext(ctx.Request.Context(), "google sign-in failed", slog.String(logging.FieldEvent, loginRedirectLogEvent), slog.String(logging.FieldErrorCode, string(appErr.Code)))
		}
	}
	target := c.webURL + loginPagePath + "?" + url.Values{loginErrorQuery: {code}}.Encode()
	ctx.Redirect(http.StatusFound, target)
}
