// Package controller serves the Google routes: the org's connection, the OAuth callback and the Picker config. It reads
// the request, calls the service and writes a DTO.
package controller

import (
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googledto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/dto"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	googleservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// CallbackPath is where Google sends the browser back (through the web origin); CORE_GOOGLE_REDIRECT_URL points at it.
	CallbackPath = "/api/v1/google/oauth/callback"
	// ConnectionPath, StartPath and PickerConfigPath are the org-scoped routes.
	ConnectionPath   = "/api/v1/orgs/:orgId/google/connection"
	StartPath        = "/api/v1/orgs/:orgId/google/oauth/start"
	PickerConfigPath = "/api/v1/orgs/:orgId/google/picker-config"

	queryCode          = "code"
	queryState         = "state"
	queryProviderError = "error"

	// The popup page reads these two query values (frontend/app/google/connected).
	resultParam     = "status"
	resultCodeParam = "code"
	resultConnected = "connected"
	resultError     = "error"
)

// GoogleController serves the connection routes and the callback. The callback is session-only: the org comes from the
// stored state, never from the request.
type GoogleController struct {
	auth         googleservice.GoogleAuthService
	connectedURL string
}

// NewGoogleController takes the popup page the callback ends at (CORE_GOOGLE_CONNECTED_URL).
func NewGoogleController(auth googleservice.GoogleAuthService, connectedURL string) *GoogleController {
	return &GoogleController{auth: auth, connectedURL: connectedURL}
}

func (c *GoogleController) HandleGetConnection(ctx *gin.Context) {
	view, err := c.auth.Connection(ctx.Request.Context())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, googledto.NewConnectionResponse(view))
}

// HandleStart is POST …/oauth/start: the answer is the URL to open, never a redirect.
func (c *GoogleController) HandleStart(ctx *gin.Context) {
	authorizationURL, err := c.auth.Start(ctx.Request.Context())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, googledto.AuthStartResponse{AuthorizationURL: authorizationURL})
}

func (c *GoogleController) HandleDeleteConnection(ctx *gin.Context) {
	if err := c.auth.Disconnect(ctx.Request.Context()); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *GoogleController) HandlePickerConfig(ctx *gin.Context) {
	config, err := c.auth.PickerConfig(ctx.Request.Context())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, googledto.NewPickerConfigResponse(config))
}

// HandleCallback is GET …/callback. Every outcome that is not a server fault redirects to the popup page with the
// catalog code on failure (an unknown, expired or someone else's state included: there is no org to name), never Google's
// own message.
func (c *GoogleController) HandleCallback(ctx *gin.Context) {
	query := ctx.Request.URL.Query()
	err := c.auth.Callback(ctx.Request.Context(), googlemodel.OAuthCallback{State: query.Get(queryState), Code: query.Get(queryCode),
		ProviderError: query.Get(queryProviderError)})
	if err == nil {
		ctx.Redirect(http.StatusFound, c.result(resultConnected, ""))
		return
	}
	switch code := errors.CodeOf(err); code {
	case errors.CodeInternalError, errors.CodeUnauthenticated:
		httpx.Fail(ctx, err)
	default:
		ctx.Redirect(http.StatusFound, c.result(resultError, string(code)))
	}
}

// result builds the popup URL; a configured URL that cannot be parsed was refused at startup.
func (c *GoogleController) result(status, code string) string {
	target, err := url.Parse(c.connectedURL)
	if err != nil {
		return c.connectedURL
	}
	values := target.Query()
	values.Set(resultParam, status)
	if code != "" {
		values.Set(resultCodeParam, code)
	}
	target.RawQuery = values.Encode()
	return target.String()
}
