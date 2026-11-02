package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	composiodto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/dto"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

// ComposioController serves /api/v1/orgs/{orgId}/composio; RequireOrg has already scoped the request to the org, so
// there is no id in the path to guess.
type ComposioController struct {
	service  composioservice.ComposioService
	maxBytes int64
}

func NewComposioController(service composioservice.ComposioService, maxBodyBytes int64) *ComposioController {
	return &ComposioController{service: service, maxBytes: maxBodyBytes}
}

func (c *ComposioController) HandleGetSettings(ctx *gin.Context) {
	settings, err := c.service.Settings(ctx.Request.Context())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, composiodto.NewSettingsResponse(settings))
}

// HandlePutKey stores the API key; the response has no body so the value cannot be echoed back.
func (c *ComposioController) HandlePutKey(ctx *gin.Context) {
	var request composiodto.KeyRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.service.SetKey(ctx.Request.Context(), request.Value); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *ComposioController) HandlePutToolkits(ctx *gin.Context) {
	var request composiodto.ToolkitsRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	settings, err := c.service.SetToolkits(ctx.Request.Context(), request.Toolkits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, composiodto.NewSettingsResponse(settings))
}

func (c *ComposioController) HandleDelete(ctx *gin.Context) {
	if err := c.service.Delete(ctx.Request.Context()); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

// HandleRefresh is POST /composio/refresh: sync the meta tools now, then answer with the settings, whose status is the
// outcome. Why Composio cannot be used is the point of this call, so its upstream codes keep their code.
func (c *ComposioController) HandleRefresh(ctx *gin.Context) {
	if _, err := c.service.Refresh(ctx.Request.Context()); err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	c.HandleGetSettings(ctx)
}

// HandleListAccounts is GET /composio/accounts. Why Composio cannot be used is the point of this call, so its
// upstream codes keep their code instead of collapsing into INTERNAL_ERROR.
func (c *ComposioController) HandleListAccounts(ctx *gin.Context) {
	accounts, err := c.service.Accounts(ctx.Request.Context())
	if err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	httpx.Success(ctx, http.StatusOK, composiodto.NewAccountResponses(accounts))
}
