package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
)

func (c *VisitorController) HandlePublicConversations(ctx *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(ctx.Request.Context())
	if !ok {
		httpx.Fail(ctx, errors.ErrVisitorTokenInvalid)
		return
	}
	params, err := pagination.FromQuery(ctx, c.publicConversationLimits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.visitors.PublicConversations(ctx.Request.Context(), claims, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewVisitorConversationResponses(page.Items), page.Info(params), err)
}

func (c *VisitorController) HandlePublicTranscript(ctx *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(ctx.Request.Context())
	if !ok {
		httpx.Fail(ctx, errors.ErrVisitorTokenInvalid)
		return
	}
	id, err := uuid.Parse(ctx.Param(pathConversationID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrConversationNotFound)
		return
	}
	transcript, err := c.visitors.PublicTranscript(ctx.Request.Context(), claims, id)
	httpx.Respond(ctx, http.StatusOK, dto.NewPublicTranscriptResponse(transcript), err)
}

func (c *VisitorController) HandlePublicMessages(ctx *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(ctx.Request.Context())
	if !ok {
		httpx.Fail(ctx, errors.ErrVisitorTokenInvalid)
		return
	}
	id, err := uuid.Parse(ctx.Param(pathConversationID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrConversationNotFound)
		return
	}
	params, err := pagination.FromQuery(ctx, c.messageLimits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.visitors.PublicMessages(ctx.Request.Context(), claims, id, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewVisitorMessageResponses(page.Items), page.Info(params), err)
}
