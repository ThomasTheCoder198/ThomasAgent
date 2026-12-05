package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	PathParamConversationID = "conversationId"
	// QueryOwner picks whose conversations the list returns: ownerMe (default) or ownerAll (needs conversations.read).
	QueryOwner = "owner"
	ownerMe    = "me"
	ownerAll   = "all"
)

// ownerFilter reads the owner query; anything but me or all is a validation error on the field.
func ownerFilter(ctx *gin.Context) (model.OwnerFilter, error) {
	switch ctx.Query(QueryOwner) {
	case "", ownerMe:
		return model.OwnerMine, nil
	case ownerAll:
		return model.OwnerAll, nil
	default:
		return model.OwnerMine, errors.FieldError(QueryOwner, errors.FieldCodeInvalid)
	}
}

// ConversationController serves /api/v1/orgs/{orgId}/conversations; a malformed id is CONVERSATION_NOT_FOUND.
type ConversationController struct {
	conversationService service.ConversationService
	limits              pagination.Limits
	maxBodyBytes        int64
}

func NewConversationController(conversationService service.ConversationService, paging config.ConversationConfig, maxBodyBytes int64) *ConversationController {
	return &ConversationController{conversationService: conversationService, limits: pagination.Limits{Default: paging.PageDefaultLimit, Max: paging.PageMaxLimit}, maxBodyBytes: maxBodyBytes}
}

func conversationID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamConversationID))
	if err != nil {
		return uuid.Nil, errors.ErrConversationNotFound
	}
	return id, nil
}

func (c *ConversationController) HandleListConversations(ctx *gin.Context) {
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	owner, err := ownerFilter(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.conversationService.List(ctx.Request.Context(), params, owner)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewConversationSummaryResponses(page.Items), page.Info(params), err)
}

func (c *ConversationController) HandleGetConversation(ctx *gin.Context) {
	id, err := conversationID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	detail, err := c.conversationService.Get(ctx.Request.Context(), id)
	httpx.Respond(ctx, http.StatusOK, dto.NewConversationDetailResponse(detail), err)
}

func (c *ConversationController) HandleRenameConversation(ctx *gin.Context) {
	id, err := conversationID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var request dto.RenameConversationRequest
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &request, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	if err := c.conversationService.Rename(ctx.Request.Context(), id, request.Title); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *ConversationController) HandleDeleteConversation(ctx *gin.Context) {
	id, err := conversationID(ctx)
	if err == nil {
		err = c.conversationService.Delete(ctx.Request.Context(), id)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *ConversationController) HandleListMessages(ctx *gin.Context) {
	id, err := conversationID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.conversationService.Messages(ctx.Request.Context(), id, params)
	httpx.RespondPage(ctx, http.StatusOK, dto.NewMessageResponses(page.Items), page.Info(params), err)
}
