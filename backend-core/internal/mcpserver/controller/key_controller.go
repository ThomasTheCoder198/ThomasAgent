// Package controller serves the operator's MCP key API; handlers read the request, call the service and write a DTO.
package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	// PathParamAgentID and PathParamKeyID are the route parameters.
	PathParamAgentID = "agentId"
	PathParamKeyID   = "keyId"

	// fieldBody names the whole request body in the field error of a patch that carries no field.
	fieldBody = "body"
)

// KeyControllerParams are the settings NewMCPKeyController needs besides the service.
type KeyControllerParams struct {
	MaxBodyBytes int64
	Limits       pagination.Limits
	// PublicOrigin is CORE_MCP_SERVER_PUBLIC_ORIGIN and Enabled is CORE_MCP_SERVER_ENABLED: the list tells the operator
	// where the endpoint is and whether anything answers there.
	PublicOrigin string
	Enabled      bool
}

// MCPKeyController serves /api/v1/orgs/{orgId}/agents/{agentId}/mcp-keys; RequireOrg has already scoped the request
// to the org. A malformed id is "not found" like a missing one, so ids never leak through validation errors.
type MCPKeyController struct {
	keys service.MCPKeyService
	KeyControllerParams
}

func NewMCPKeyController(keys service.MCPKeyService, params KeyControllerParams) *MCPKeyController {
	return &MCPKeyController{keys: keys, KeyControllerParams: params}
}

func parseID(ctx *gin.Context, param string, notFound error) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(param))
	if err != nil {
		return uuid.Nil, notFound
	}
	return id, nil
}

func (c *MCPKeyController) HandleListKeys(ctx *gin.Context) {
	agent, err := parseID(ctx, PathParamAgentID, errors.ErrAgentNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.Limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.keys.List(ctx.Request.Context(), agent, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewKeyListResponse(page.Items, model.EndpointURL(c.PublicOrigin, agent), c.Enabled, membermiddleware.SeesMoney(ctx.Request.Context())), page.Info(params), err)
}

func (c *MCPKeyController) HandleCreateKey(ctx *gin.Context) {
	agent, err := parseID(ctx, PathParamAgentID, errors.ErrAgentNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.KeyRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.MaxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, secret, err := c.keys.Create(ctx.Request.Context(), agent, request.ToInput())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusCreated, dto.NewKeyCreatedResponse(view, secret, model.EndpointURL(c.PublicOrigin, agent), membermiddleware.SeesMoney(ctx.Request.Context())))
}

func (c *MCPKeyController) HandleUpdateKey(ctx *gin.Context) {
	agent, key, err := c.ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.KeyPatchRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.MaxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	patch := request.ToPatch()
	if patch.Name == nil && !patch.RatePerMinute.Present && !patch.DailyCapUSD.Present && !patch.ExpiresAt.Present {
		httpx.Fail(ctx, errors.FieldError(fieldBody, errors.FieldCodeRequired)) // the contract needs at least one field
		return
	}
	view, err := c.keys.Update(ctx.Request.Context(), agent, key, patch)
	respondKey(ctx, view, err)
}

func (c *MCPKeyController) HandleRevokeKey(ctx *gin.Context) {
	agent, key, err := c.ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.keys.Revoke(ctx.Request.Context(), agent, key)
	respondKey(ctx, view, err)
}

func (c *MCPKeyController) ids(ctx *gin.Context) (agent, key uuid.UUID, err error) {
	if agent, err = parseID(ctx, PathParamAgentID, errors.ErrMCPKeyNotFound); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if key, err = parseID(ctx, PathParamKeyID, errors.ErrMCPKeyNotFound); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return agent, key, nil
}

func respondKey(ctx *gin.Context, view model.KeyView, err error) {
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, dto.NewKeyResponse(view, membermiddleware.SeesMoney(ctx.Request.Context())))
}
