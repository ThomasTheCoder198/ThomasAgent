package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
)

const pathSourceNumber = "n"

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

// HandlePublicSourcePreview is the viewer widget's evidence preview. A source number that is not a positive integer is
// the same 404 as one the conversation never stored.
func (c *VisitorController) HandlePublicSourcePreview(ctx *gin.Context) {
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
	n, err := strconv.Atoi(ctx.Param(pathSourceNumber))
	if err != nil || n < 1 {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	preview, err := c.visitors.PublicSourcePreview(ctx.Request.Context(), claims, id, n)
	httpx.Respond(ctx, http.StatusOK, dto.NewSourcePreviewResponse(preview), err)
}
