package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const (
	queryFrom  = "from"
	queryTo    = "to"
	queryOrgID = "orgId"
)

// UsageController serves the session-only platform usage endpoint (R11).
type UsageController struct {
	usageService service.UsageService
	breakdown    service.BreakdownService
	limits       pagination.Limits
}

func NewUsageController(usage service.UsageService, limits ...pagination.Limits) *UsageController {
	controller := &UsageController{usageService: usage, breakdown: service.NewBreakdownService(usage)}
	if len(limits) > 0 {
		controller.limits = limits[0]
	}
	return controller
}

// HandleGetUsage returns a session-authenticated aggregate for the requested UTC range.
func (c *UsageController) HandleGetUsage(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	summary, next, err := c.breakdown.SummaryPage(ctx.Request.Context(), ctx.Query(queryFrom), ctx.Query(queryTo), ctx.Query(queryOrgID), params)
	page := pagination.Page[struct{}]{NextCursor: next}
	httpx.RespondPage(ctx, http.StatusOK, dto.NewUsageSummary(summary), page.Info(params), err)
}
func (c *UsageController) HandleListDays(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.breakdown.Days(ctx.Request.Context(), ctx.Query(queryFrom), ctx.Query(queryTo), ctx.Query(queryOrgID), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewDays(page.Items), page.Info(params), err)
}
func (c *UsageController) HandleListModels(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.breakdown.Models(ctx.Request.Context(), ctx.Query(queryFrom), ctx.Query(queryTo), ctx.Query(queryOrgID), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewModels(page.Items), page.Info(params), err)
}
func (c *UsageController) HandleListRoles(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.breakdown.Roles(ctx.Request.Context(), ctx.Query(queryFrom), ctx.Query(queryTo), ctx.Query(queryOrgID), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewRoles(page.Items), page.Info(params), err)
}
func (c *UsageController) HandleListTools(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.breakdown.Tools(ctx.Request.Context(), ctx.Query(queryFrom), ctx.Query(queryTo), ctx.Query(queryOrgID), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewTools(page.Items), page.Info(params), err)
}
