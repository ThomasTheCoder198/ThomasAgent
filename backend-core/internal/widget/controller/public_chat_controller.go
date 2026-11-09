package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	chatcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	headerAcceptLanguage = "Accept-Language"
	// HeaderConversationID tells the frame which conversation a first message created, before the first stream byte.
	HeaderConversationID = "X-Conversation-Id"
	pathRunID            = "runId"
)

// PublicChatController serves the visitor's chat stream and stop on the widget listener. Steer, approval and regenerate
// have no public route.
type PublicChatController struct {
	chat         service.PublicChatService
	streamer     *chatcontroller.RunStreamer
	clientIPs    *httpx.ClientIPResolver
	httpConfig   config.HTTPConfig
	maxBodyBytes int64
}

func NewPublicChatController(chat service.PublicChatService, clientIPs *httpx.ClientIPResolver, httpConfig config.HTTPConfig, maxBodyBytes int64) *PublicChatController {
	return &PublicChatController{chat: chat, streamer: chatcontroller.NewRunStreamer(chat, httpConfig), clientIPs: clientIPs, httpConfig: httpConfig, maxBodyBytes: maxBodyBytes}
}

// HandleChat answers JSON errors until the run has begun, then streams, exactly like the app chat route.
func (c *PublicChatController) HandleChat(ctx *gin.Context) {
	claims, ok := middleware.ClaimsFromContext(ctx.Request.Context())
	if !ok {
		httpx.Fail(ctx, errors.ErrVisitorTokenInvalid)
		return
	}
	var body dto.ChatRequest
	if err := chatcontroller.DecodeBoundedBody(ctx, &body, c.httpConfig.RequestTimeout, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	message, err := body.UserMessage()
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	started, visibility, err := c.chat.Begin(ctx.Request.Context(), claims, service.PublicChatInput{
		ConversationID: body.ConversationID, Message: message, ClientIP: c.clientIPs.Resolve(ctx.Request),
		Lang: errors.LangFromHeader(ctx.GetHeader(headerAcceptLanguage)),
	})
	if err != nil {
		failWithRetryAfter(ctx, err)
		return
	}
	// Every frame goes through the stored-history filter, so a visitor never sees more live than from history (R9).
	c.streamer.Stream(ctx, started, map[string]string{HeaderConversationID: started.ConversationID.String()}, func(frame []byte) ([]byte, bool) {
		return model.FilterFrame(frame, visibility)
	})
}

// HandleStop stops the visitor's own run. A run of another visitor, or an unknown one, is the same 404.
func (c *PublicChatController) HandleStop(ctx *gin.Context) {
	runID, err := uuid.Parse(ctx.Param(pathRunID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	if _, err := c.chat.Stop(ctx.Request.Context(), runID); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
