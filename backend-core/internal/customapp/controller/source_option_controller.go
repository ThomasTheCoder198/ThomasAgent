package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	appdto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/dto"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	appservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

type SourceOptionController struct {
	service appservice.SourceOptionService
	limits  pagination.Limits
}

func NewSourceOptionController(service appservice.SourceOptionService, limits pagination.Limits) *SourceOptionController {
	return &SourceOptionController{service: service, limits: limits}
}

func (c *SourceOptionController) HandleList(ctx *gin.Context) {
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
	page, err := c.service.List(ctx.Request.Context(), id, appmodel.SourceOptionQuery{Kind: appmodel.SourceKind(ctx.Query(appmodel.QueryKind)), Scope: appmodel.SourceScope(ctx.Query(appmodel.QueryScope)), Text: ctx.Query(pagination.QueryText), Params: params})
	counts := appdto.SourceCountsResponse{All: page.Counts.All, Enabled: page.Counts.Enabled, Attention: page.Counts.Attention}
	httpx.RespondPageWithCounts(ctx, http.StatusOK, appdto.NewSourceOptionResponses(page.Items), page.Info(params), counts, err)
}
