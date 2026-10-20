package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

// SteerController serves the steer endpoint. Unlike the chat stream it is a short request, so it sits behind
// LimitRequestDuration like every other JSON route and needs no body-read deadline of its own.
type SteerController struct {
	steers       service.SteerService
	maxBodyBytes int64
}

func NewSteerController(steers service.SteerService, maxBodyBytes int64) *SteerController {
	return &SteerController{steers: steers, maxBodyBytes: maxBodyBytes}
}

// HandleSteer answers 202 once the text is queued. A run that is missing, another org's or user's, or finished is
// RUN_NOT_ACTIVE, the same answer for all of them (Q8); a malformed id is NOT_FOUND as on the stop route.
func (c *SteerController) HandleSteer(ctx *gin.Context) {
	runID, err := uuid.Parse(ctx.Param(PathParamRunID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	var body dto.SteerRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &body, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	err = c.steers.Steer(ctx.Request.Context(), runID, body.Text)
	httpx.Respond(ctx, http.StatusAccepted, dto.SteerAccepted{Queued: true}, err)
}
