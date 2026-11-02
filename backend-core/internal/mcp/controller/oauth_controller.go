package controller

import (
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/dto"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// CallbackPath is where the authorization server sends the browser back; CORE_MCP_OAUTH_REDIRECT_URL points at it.
	CallbackPath = "/api/v1/mcp/oauth/callback"
	// StartPath is the org-scoped route that opens an authorization.
	StartPath = "/api/v1/orgs/:orgId/mcp-servers/:serverId/oauth/start"

	queryCode          = "code"
	queryState         = "state"
	queryProviderError = "error"

	// serverPagePath is the Tools page of one MCP server in the frontend; the callback sends the browser back to it.
	serverPagePath  = "/tools/mcp/"
	resultParam     = "oauth"
	resultOK        = "ok"
	resultError     = "error"
	resultCodeParam = "code"
)

// OAuthController serves the two OAuth routes: start (inside an org) and the callback (the session only: the tenant
// comes from the stored state, never from the request, R19).
type OAuthController struct {
	oauth mcpservice.OAuthService
}

func NewOAuthController(oauth mcpservice.OAuthService) *OAuthController {
	return &OAuthController{oauth: oauth}
}

// HandleStart is POST …/oauth/start: the answer is the URL to open, never a redirect, so the UI decides how to open it.
func (c *OAuthController) HandleStart(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	authorizationURL, err := c.oauth.Start(ctx.Request.Context(), id)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, mcpdto.OAuthStartResponse{AuthorizationURL: authorizationURL})
}

// HandleCallback is GET …/callback. A state that is unknown, expired or someone else's has no server to go back to, so
// it is a plain 400. Once the state is valid every outcome redirects to that server's page, with the catalog code on
// failure and never the authorization server's own message.
func (c *OAuthController) HandleCallback(ctx *gin.Context) {
	query := ctx.Request.URL.Query()
	serverID, err := c.oauth.Callback(ctx.Request.Context(), mcpmodel.OAuthCallback{State: query.Get(queryState), Code: query.Get(queryCode),
		ProviderError: query.Get(queryProviderError)})
	switch {
	case err == nil:
		ctx.Redirect(http.StatusFound, serverPage(serverID.String(), resultOK, ""))
	case serverID == uuid.Nil || errors.CodeOf(err) == errors.CodeInternalError:
		httpx.Fail(ctx, err)
	default:
		ctx.Redirect(http.StatusFound, serverPage(serverID.String(), resultError, string(errors.CodeOf(err))))
	}
}

func serverPage(id, result, code string) string {
	values := url.Values{resultParam: {result}}
	if code != "" {
		values.Set(resultCodeParam, code)
	}
	return serverPagePath + id + "?" + values.Encode()
}
