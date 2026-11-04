package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	pathVisitorID      = "visitorId"
	pathConversationID = "conversationId"
	queryCursor        = "cursor"
)

type VisitorController struct{ visitors service.VisitorService }

func NewVisitorController(visitors service.VisitorService) *VisitorController {
	return &VisitorController{visitors: visitors}
}
func (c *VisitorController) HandleListVisitors(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.visitors.List(ctx.Request.Context(), agent, ctx.Query(queryCursor))
	httpx.Respond(ctx, http.StatusOK, dto.NewVisitorsResponse(page), err)
}
func (c *VisitorController) HandleVisitorConversations(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	items, err := c.visitors.Conversations(ctx.Request.Context(), agent, ctx.Param(pathVisitorID))
	httpx.Respond(ctx, http.StatusOK, dto.NewVisitorConversationsResponse(items), err)
}
func (c *VisitorController) HandleVisitorTranscript(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	cid, err := uuid.Parse(ctx.Param(pathConversationID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrConversationNotFound)
		return
	}
	transcript, err := c.visitors.Transcript(ctx.Request.Context(), agent, ctx.Param(pathVisitorID), cid)
	httpx.Respond(ctx, http.StatusOK, dto.NewVisitorTranscriptResponse(transcript), err)
}
func (c *VisitorController) HandleEraseVisitor(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	err = c.visitors.Erase(ctx.Request.Context(), agent, ctx.Param(pathVisitorID))
	httpx.Respond(ctx, http.StatusOK, struct{}{}, err)
}
