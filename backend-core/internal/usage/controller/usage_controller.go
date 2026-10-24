package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

// UsageController serves the session-only platform usage endpoint (R11).
type UsageController struct{ usageService service.UsageService }

func NewUsageController(usageService service.UsageService) *UsageController {
	return &UsageController{usageService: usageService}
}

// HandleGetUsage returns a session-authenticated aggregate for the requested UTC range.
func (c *UsageController) HandleGetUsage(ctx *gin.Context) {
	summary, err := c.usageService.Summary(ctx.Request.Context(), ctx.Query("from"), ctx.Query("to"), ctx.Query("orgId"))
	httpx.Respond(ctx, http.StatusOK, dto.NewUsageSummary(summary), err)
}
