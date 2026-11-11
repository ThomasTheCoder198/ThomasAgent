package controller

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	composiodto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/dto"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

// maxUpstreamCursorLen bounds the Composio cursor a client may send back: it is passed through untouched, so only its size is checked.
const maxUpstreamCursorLen = 512

// ComposioController serves /api/v1/orgs/{orgId}/composio; RequireOrg has already scoped the request to the org, so
// there is no id in the path to guess.
type ComposioController struct {
	service  composioservice.ComposioService
	maxBytes int64
	limits   pagination.Limits
}

func NewComposioController(service composioservice.ComposioService, maxBodyBytes int64, limits pagination.Limits) *ComposioController {
	return &ComposioController{service: service, maxBytes: maxBodyBytes, limits: limits}
}

func (c *ComposioController) HandleGetSettings(ctx *gin.Context) {
	settings, err := c.service.Settings(ctx.Request.Context())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Success(ctx, http.StatusOK, composiodto.NewSettingsResponse(settings))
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
	params, err := pagination.FromQuery(ctx, c.limits)
	if err == nil && len(params.Cursor) > maxUpstreamCursorLen {
		err = errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.service.Accounts(ctx.Request.Context(), params)
	if err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	httpx.RespondPage(ctx, http.StatusOK, composiodto.NewAccountResponses(page.Items), page.Info(params), nil)
}

const (
	queryCategory  = "category"
	queryConnected = "connected"
	paramSlug      = "slug"
	// maxSearchLen bounds the search text sent on to Composio.
	maxSearchLen = 100
)

// HandleListToolkits is GET /composio/toolkits: the catalog (or with connected=true the org's own toolkits) with the
// org's state of each. Composio's own cursor pages it; a failure keeps its upstream code like the accounts list.
func (c *ComposioController) HandleListToolkits(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	search := strings.TrimSpace(ctx.Query(pagination.QueryText))
	category := strings.TrimSpace(ctx.Query(queryCategory))
	if err == nil && (len(params.Cursor) > maxUpstreamCursorLen || len(search) > maxSearchLen || len(category) > maxSearchLen) {
		err = errors.FieldError(pagination.QueryText, errors.FieldCodeInvalid)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	query := composiomodel.ToolkitQuery{Search: search, Category: category, Connected: ctx.Query(queryConnected) == "true"}
	page, err := c.service.Toolkits(ctx.Request.Context(), query, params)
	if err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	httpx.RespondPage(ctx, http.StatusOK, composiodto.NewToolkitResponses(page.Items), page.Info(params), nil)
}

// HandleGetToolkit is GET /composio/toolkits/{slug}: the live state of one toolkit, never cached.
func (c *ComposioController) HandleGetToolkit(ctx *gin.Context) {
	status, err := c.service.Toolkit(ctx.Request.Context(), ctx.Param(paramSlug))
	if err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	httpx.Success(ctx, http.StatusOK, composiodto.NewToolkitStatusResponse(status))
}

// HandleConnect is POST /composio/toolkits/{slug}/connect.
func (c *ComposioController) HandleConnect(ctx *gin.Context) {
	link, err := c.service.Connect(ctx.Request.Context(), ctx.Param(paramSlug))
	if err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	httpx.Success(ctx, http.StatusOK, composiodto.NewConnectResponse(link))
}

// HandleDisconnect is DELETE /composio/toolkits/{slug}/account; disconnecting nothing succeeds.
func (c *ComposioController) HandleDisconnect(ctx *gin.Context) {
	if err := c.service.Disconnect(ctx.Request.Context(), ctx.Param(paramSlug)); err != nil {
		httpx.FailExposing(ctx, err, errors.CodeComposioUnavailable, errors.CodeComposioRejected)
		return
	}
	ctx.Status(http.StatusNoContent)
}
