package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const collectionServerID = "serverId"

type CollectionController struct {
	collections service.CollectionService
	limits      pagination.Limits
}

func NewCollectionController(collections service.CollectionService, limits pagination.Limits) *CollectionController {
	return &CollectionController{collections: collections, limits: limits}
}

func (c *CollectionController) HandleAppDetail(ctx *gin.Context) {
	id, err := appID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	app, err := c.collections.App(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, dto.NewAppDetailResponse(model.AppDetail{App: app}), err)
}

func (c *CollectionController) HandleAppTools(ctx *gin.Context) {
	c.tools(ctx, model.SourceKindApp, PathParamAppID, errors.ErrAppNotFound)
}
func (c *CollectionController) HandleMCPTools(ctx *gin.Context) {
	c.tools(ctx, model.SourceKindMCP, collectionServerID, errors.ErrMCPServerNotFound)
}
func (c *CollectionController) HandleComposioTools(ctx *gin.Context) {
	c.tools(ctx, model.SourceKindComposio, "", nil)
}

func (c *CollectionController) tools(ctx *gin.Context, kind model.SourceKind, param string, missing error) {
	id := uuid.Nil
	if param != "" {
		var err error
		id, err = uuid.Parse(ctx.Param(param))
		if err != nil {
			httpx.Fail(ctx, missing)
			return
		}
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.collections.Tools(ctx.Request.Context(), kind, id, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewToolResponses(page.Items), page.Info(params), err)
}
func (c *CollectionController) HandleAppVersions(ctx *gin.Context) {
	id, err := appID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, active, err := c.collections.Versions(ctx.Request.Context(), id, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewAppVersionResponses(page.Items, active), page.Info(params), err)
}
func (c *CollectionController) HandleAgentSources(ctx *gin.Context) {
	id, err := agentID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	selection, next, err := c.collections.AgentSources(ctx.Request.Context(), id, params)
	page := pagination.Page[uuid.UUID]{NextCursor: next}
	httpx.RespondPage(ctx, http.StatusOK, dto.NewAgentToolSourcesResponse(selection), page.Info(params), err)
}
