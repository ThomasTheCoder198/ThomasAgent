package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	pathVisitorID      = "visitorId"
	pathConversationID = "conversationId"
)

type VisitorController struct {
	visitors                 service.VisitorService
	limits                   pagination.Limits
	messageLimits            pagination.Limits
	publicConversationLimits pagination.Limits
}

func NewVisitorController(visitors service.VisitorService, limits pagination.Limits, messageLimits ...pagination.Limits) *VisitorController {
	controller := &VisitorController{visitors: visitors, limits: limits, messageLimits: limits, publicConversationLimits: limits}
	if len(messageLimits) > 0 {
		controller.messageLimits = messageLimits[0]
	}
	if len(messageLimits) > 1 {
		controller.publicConversationLimits = messageLimits[1]
	}
	return controller
}
func (c *VisitorController) HandleListVisitors(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.visitors.List(ctx.Request.Context(), agent, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewVisitorResponses(page.Items, membermiddleware.SeesMoney(ctx.Request.Context())), page.Info(params), err)
}
func (c *VisitorController) HandleVisitorConversations(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.visitors.Conversations(ctx.Request.Context(), agent, ctx.Param(pathVisitorID), params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewVisitorConversationResponses(page.Items), page.Info(params), err)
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

func (c *VisitorController) HandleVisitorMessages(ctx *gin.Context) {
	agent, err := agentID(ctx, errors.ErrWidgetNotFound)
	if err != nil {
		httpx.Fail(ctx, err)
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
	page, err := c.visitors.TranscriptMessages(ctx.Request.Context(), agent, ctx.Param(pathVisitorID), id, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewVisitorMessageResponses(page.Items), page.Info(params), err)
}
