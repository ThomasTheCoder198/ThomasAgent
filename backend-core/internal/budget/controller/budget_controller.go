package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

// BudgetController serves /api/v1/budget. The routes sit on the session group (R11): the actor of a write is the
// session's user.
type BudgetController struct {
	budgetService service.BudgetService
	maxBodyBytes  int64
}

func NewBudgetController(budgetService service.BudgetService, maxBodyBytes int64) *BudgetController {
	return &BudgetController{budgetService: budgetService, maxBodyBytes: maxBodyBytes}
}

func (c *BudgetController) HandleGetBudget(ctx *gin.Context) {
	status, err := c.budgetService.Status(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, dto.NewStatusResponse(status), err)
}

func (c *BudgetController) HandleUpdateLimits(ctx *gin.Context) {
	actor, err := sessionUser(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.LimitsRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	limits, err := request.ToLimits()
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	status, err := c.budgetService.UpdateLimits(ctx.Request.Context(), actor, limits)
	httpx.Respond(ctx, http.StatusOK, dto.NewStatusResponse(status), err)
}

func (c *BudgetController) HandleRaiseToday(ctx *gin.Context) {
	actor, err := sessionUser(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.RaiseRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	dailyUSD, err := request.ToDailyUSD()
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	status, err := c.budgetService.RaiseToday(ctx.Request.Context(), actor, dailyUSD)
	httpx.Respond(ctx, http.StatusOK, dto.NewStatusResponse(status), err)
}

// The org routes (M6 6.2-5) sit behind RequireOrg, which puts the org on ctx: the service reads the tenant from there,
// so no handler passes an org id on from the URL or the body.

func (c *BudgetController) HandleGetOrgBudget(ctx *gin.Context) {
	status, err := c.budgetService.OrgStatus(ctx.Request.Context())
	httpx.Respond(ctx, http.StatusOK, dto.NewOrgStatusResponse(status), err)
}

func (c *BudgetController) HandleUpdateOrgLimits(ctx *gin.Context) {
	actor, err := sessionUser(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.OrgLimitsRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	limits, err := request.ToOrgLimits()
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	status, err := c.budgetService.UpdateOrgLimits(ctx.Request.Context(), actor, limits)
	httpx.Respond(ctx, http.StatusOK, dto.NewOrgStatusResponse(status), err)
}

func (c *BudgetController) HandleRaiseOrgToday(ctx *gin.Context) {
	actor, err := sessionUser(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.RaiseRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	dailyUSD, err := request.ToDailyUSD()
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	status, err := c.budgetService.RaiseOrgToday(ctx.Request.Context(), actor, dailyUSD)
	httpx.Respond(ctx, http.StatusOK, dto.NewOrgStatusResponse(status), err)
}

// sessionUser is the id RequireSession authenticated; a request that reaches a budget write without one is a wiring bug.
func sessionUser(ctx *gin.Context) (uuid.UUID, error) {
	user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
	if !ok {
		return uuid.Nil, errors.ErrUnauthenticated
	}
	return user.ID, nil
}
