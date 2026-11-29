// Package controller serves /api/v1/orgs/{orgId}/conversations/{conversationId}/attachments. It reads the request,
// calls the service and writes a DTO; ownership of the conversation is the service's rule.
package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const (
	headerCacheControl       = "Cache-Control"
	privateCachePrefix       = "private, max-age="
	headerContentTypeOptions = "X-Content-Type-Options"
	contentTypeNoSniff       = "nosniff"
	headerContentDisposition = "Content-Disposition"
	dispositionInline        = "inline"
	PathParamConversationID  = "conversationId"
	PathParamAttachmentID    = "attachmentId"

	// CollectionPath and the paths below are the route patterns the router registers.
	ContentPath    = ItemPath + "/content"
	CollectionPath = "/api/v1/orgs/:orgId/conversations/:conversationId/attachments"
	ImagePath      = ItemPath + "/image"
	ItemPath       = CollectionPath + "/:attachmentId"
	ConfirmPath    = ItemPath + "/confirm"
	SaveToKBPath   = ItemPath + "/save-to-kb"
)

// RequestRecorder counts attachment API requests (metrics.Metrics satisfies it); it is optional.
type RequestRecorder interface {
	ObserveAttachmentRequest(route, outcome string)
}

type AttachmentController struct {
	attachments      service.AttachmentService
	limits           pagination.Limits
	imageCacheMaxAge int
	maxBodyBytes     int64
	recorder         RequestRecorder
}

func NewAttachmentController(attachments service.AttachmentService, limits pagination.Limits, maxBodyBytes int64, recorder RequestRecorder, imageCacheMaxAge ...int) *AttachmentController {
	cacheAge := 0
	if len(imageCacheMaxAge) > 0 {
		cacheAge = imageCacheMaxAge[0]
	}
	return &AttachmentController{attachments: attachments, limits: limits, maxBodyBytes: maxBodyBytes, recorder: recorder, imageCacheMaxAge: cacheAge}
}

// count records the request once its handler has answered, so the outcome is the status the client got. It is deferred
// first thing in every handler, which also counts requests refused before the service runs (a malformed id).
func (c *AttachmentController) count(ctx *gin.Context, route string) {
	if c.recorder == nil {
		return
	}
	outcome := metrics.AttachmentOutcomeOK
	if ctx.Writer.Status() >= http.StatusBadRequest {
		outcome = metrics.AttachmentOutcomeError
	}
	c.recorder.ObserveAttachmentRequest(route, outcome)
}

// conversationID and ids answer the not-found code of what the path names: a malformed id never reaches the database.
func conversationID(ctx *gin.Context) (uuid.UUID, error) {
	id, err := uuid.Parse(ctx.Param(PathParamConversationID))
	if err != nil {
		return uuid.Nil, errors.ErrConversationNotFound
	}
	return id, nil
}

func ids(ctx *gin.Context) (uuid.UUID, uuid.UUID, error) {
	conversation, err := conversationID(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	attachment, err := uuid.Parse(ctx.Param(PathParamAttachmentID))
	if err != nil {
		return uuid.Nil, uuid.Nil, errors.ErrAttachmentNotFound
	}
	return conversation, attachment, nil
}

func (c *AttachmentController) HandlePresign(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRoutePresign)
	conversation, err := conversationID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	var body dto.AttachmentInput
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, &body, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	upload, err := c.attachments.Presign(ctx.Request.Context(), conversation, body.ToModel())
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Respond(ctx, http.StatusCreated, dto.NewUploadResponse(upload), nil)
}

func (c *AttachmentController) HandleConfirm(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteConfirm)
	conversation, attachment, err := ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.attachments.Confirm(ctx.Request.Context(), conversation, attachment)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Respond(ctx, http.StatusOK, dto.NewAttachmentResponse(view), nil)
}

func (c *AttachmentController) HandleGet(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteGet)
	conversation, attachment, err := ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	view, err := c.attachments.Get(ctx.Request.Context(), conversation, attachment)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Respond(ctx, http.StatusOK, dto.NewAttachmentResponse(view), nil)
}

func (c *AttachmentController) HandleList(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteList)
	conversation, err := conversationID(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	params, err := pagination.FromQuery(ctx, c.limits)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	page, err := c.attachments.List(ctx.Request.Context(), conversation, params)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.RespondPage(ctx, http.StatusOK, dto.NewAttachmentResponses(page.Items), page.Info(params), nil)
}

func (c *AttachmentController) HandleDelete(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteDelete)
	conversation, attachment, err := ids(ctx)
	if err == nil {
		err = c.attachments.Delete(ctx.Request.Context(), conversation, attachment)
	}
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}

func (c *AttachmentController) HandleSaveToKB(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteSaveToKB)
	conversation, attachment, err := ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	saved, err := c.attachments.SaveToKB(ctx.Request.Context(), conversation, attachment)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	httpx.Respond(ctx, http.StatusAccepted, dto.NewSavedToKBResponse(saved), nil)
}

func (c *AttachmentController) HandleImage(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteImage)
	conversation, attachment, err := ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	image, err := c.attachments.Image(ctx.Request.Context(), conversation, attachment)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Header(headerCacheControl, privateCachePrefix+strconv.Itoa(c.imageCacheMaxAge))
	ctx.Header(headerContentTypeOptions, contentTypeNoSniff)
	ctx.Header(headerContentDisposition, dispositionInline)
	ctx.Data(http.StatusOK, image.MediaType, image.Bytes)
}

func (c *AttachmentController) HandleContent(ctx *gin.Context) {
	defer c.count(ctx, metrics.AttachmentRouteContent)
	conversation, attachment, err := ids(ctx)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	preview, err := c.attachments.Content(ctx.Request.Context(), conversation, attachment)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Header(headerCacheControl, privateCachePrefix+strconv.Itoa(c.imageCacheMaxAge))
	httpx.Respond(ctx, http.StatusOK, dto.NewPreviewResponse(preview), nil)
}
