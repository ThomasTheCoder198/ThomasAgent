package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/dto"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

// PathParamServerID is the route parameter of /mcp-servers/:serverId.
const PathParamServerID = "serverId"

// MCPServerController serves /api/v1/orgs/{orgId}/mcp-servers; RequireOrg has already scoped the request to the org. A
// malformed id is the same not-found as a missing one, so ids never leak through validation errors.
type MCPServerController struct {
	service  mcpservice.MCPServerService
	sync     mcpservice.MCPSyncService
	oauth    mcpservice.OAuthService
	maxBytes int64
	limits   pagination.Limits
}

// ControllerOption adds an optional service to the controller.
type ControllerOption func(*MCPServerController)

// WithOAuth lets PATCH carry oauthClientId and oauthClientSecret.
func WithOAuth(oauth mcpservice.OAuthService) ControllerOption {
	return func(c *MCPServerController) { c.oauth = oauth }
}

func NewMCPServerController(service mcpservice.MCPServerService, sync mcpservice.MCPSyncService, maxBodyBytes int64, limits pagination.Limits, opts ...ControllerOption) *MCPServerController {
	c := &MCPServerController{service: service, sync: sync, maxBytes: maxBodyBytes, limits: limits}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func serverID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamServerID))
	if err != nil {
		return uuid.Nil, errors.ErrMCPServerNotFound
	}
	return id, nil
}

func (c *MCPServerController) HandleListServers(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.service.List(ctx.Request.Context(), params)
	httpx.RespondPage(ctx, http.StatusOK, mcpdto.NewServerResponses(page.Items), page.Info(params), err)
}

func (c *MCPServerController) HandleCreateServer(ctx *gin.Context) {
	var request mcpdto.CreateServerRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	server, err := c.service.Create(ctx.Request.Context(), request.ToInput())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusCreated, mcpdto.NewServerResponse(server))
}

func (c *MCPServerController) HandleGetServer(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	server, err := c.service.Get(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, mcpdto.NewServerResponse(server), err)
}

// HandleTestServer is POST …/test: a failed probe is a 200 with ok=false, so the UI can say why.
func (c *MCPServerController) HandleTestServer(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	result, err := c.sync.Test(ctx.Request.Context(), id)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, mcpdto.NewTestResponse(result))
}

// HandleRefreshServer is POST …/refresh: it syncs the tools and answers with the server and its tools. The server cause
// stays in the log only; the body names the catalog code.
func (c *MCPServerController) HandleRefreshServer(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	detail, err := c.sync.Refresh(ctx.Request.Context(), id)
	if err != nil {
		// Reporting why the server cannot be used is the point of this call, so the upstream 502 codes keep their code.
		httpx.FailExposing(ctx, err, errors.CodeMCPUnavailable, errors.CodeMCPResponseInvalid)
		return
	}
	httpx.Success(ctx, http.StatusOK, mcpdto.NewServerDetailResponse(detail))
}

func (c *MCPServerController) HandleUpdateServer(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request mcpdto.PatchServerRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	server, err := c.update(ctx.Request.Context(), id, request)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, mcpdto.NewServerResponse(server))
}

// update sends the request to one service by its shape: the OAuth client fields (their own PATCH) go to the OAuth
// service, everything else to the registry. Mixing them is refused so no request is half-applied across two
// transactions; a patch with neither goes to the registry, which names the missing field.
func (c *MCPServerController) update(ctx context.Context, id uuid.UUID, request mcpdto.PatchServerRequest) (mcpmodel.Server, error) {
	oauthPatch := request.ToOAuthPatch()
	if oauthPatch.Empty() || c.oauth == nil {
		return c.service.Update(ctx, id, request.ToPatch())
	}
	if request.HasServerFields() {
		return mcpmodel.Server{}, errors.ErrValidationFailed.WithMessage("oauthClientId and oauthClientSecret are sent in a request of their own")
	}
	if err := c.oauth.SetClient(ctx, id, oauthPatch); err != nil {
		return mcpmodel.Server{}, err
	}
	return c.service.Get(ctx, id)
}

func (c *MCPServerController) HandleDeleteServer(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err == nil {
		err = c.service.Delete(ctx.Request.Context(), id)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

// HandlePutSecret stores the header value; the response has no body so the value cannot be echoed back.
func (c *MCPServerController) HandlePutSecret(ctx *gin.Context) {
	id, err := serverID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request mcpdto.SecretRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.service.SetSecret(ctx.Request.Context(), id, request.Value); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
