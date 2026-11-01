package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/dto"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

// PathParamServerID is the route parameter of /mcp-servers/:serverId.
const PathParamServerID = "serverId"

// MCPServerController serves /api/v1/orgs/{orgId}/mcp-servers; RequireOrg has already scoped the request to the org. A
// malformed id is the same not-found as a missing one, so ids never leak through validation errors.
type MCPServerController struct {
	service  mcpservice.MCPServerService
	maxBytes int64
}

func NewMCPServerController(service mcpservice.MCPServerService, maxBodyBytes int64) *MCPServerController {
	return &MCPServerController{service: service, maxBytes: maxBodyBytes}
}

func serverID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamServerID))
	if err != nil {
		return uuid.Nil, errors.ErrMCPServerNotFound
	}
	return id, nil
}

func (c *MCPServerController) HandleListServers(ctx *gin.Context) {
	servers, err := c.service.List(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, mcpdto.NewServerResponses(servers), err)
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
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, mcpdto.NewServerDetailResponse(server))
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
	server, err := c.service.Update(ctx.Request.Context(), id, request.ToPatch())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, mcpdto.NewServerResponse(server))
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
