// Package controller serves the chat stream, the stop endpoint and the steer endpoint (steer_controller.go).
package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/costmask"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

const (
	headerAcceptLanguage = "Accept-Language"
	// PathParamRunID is the :runId segment of the run routes.
	PathParamRunID = "runId"
)

type ChatController struct {
	chat         service.ChatService
	streamer     *RunStreamer
	httpConfig   config.HTTPConfig
	maxBodyBytes int64
}

func NewChatController(chat service.ChatService, httpConfig config.HTTPConfig, maxBodyBytes int64) *ChatController {
	return &ChatController{chat: chat, streamer: NewRunStreamer(chat, httpConfig), httpConfig: httpConfig, maxBodyBytes: maxBodyBytes}
}

// HandleChat answers JSON errors until the run has begun, then streams UI Message Stream v1 (index R5). The run
// itself executes in `core worker`; this handler only starts it and relays its events.
func (c *ChatController) HandleChat(ctx *gin.Context) {
	var body dto.ChatRequest
	if err := DecodeBoundedBody(ctx, &body, c.httpConfig.RequestTimeout, c.maxBodyBytes); err != nil {
		httpx.Fail(ctx, err)
		return
	}
	requestCtx := ctx.Request.Context()
	user, ok := authmiddleware.UserFromContext(requestCtx)
	if !ok {
		httpx.Fail(ctx, errors.ErrUnauthenticated)
		return
	}
	request, err := body.ToModel(user.ID, errors.LangFromHeader(ctx.GetHeader(headerAcceptLanguage)))
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	started, err := c.chat.Begin(requestCtx, request)
	if err != nil {
		httpx.Fail(ctx, err)
		return
	}
	c.streamer.Stream(ctx, started, nil, costFilter(requestCtx)...)
}

// costFilter is D12 for the live stream: a member without usage.read gets the data-usage chunk with no costUsd. No
// principal (a test, a route outside the member chain) filters nothing; the admin and a member holding usage.read pass
// through.
func costFilter(ctx context.Context) []FrameFilter {
	principal, ok := membermiddleware.PrincipalFromContext(ctx)
	if !ok || principal.Can(permission.UsageRead) {
		return nil
	}
	return []FrameFilter{costmask.StripFrame}
}

// HandleStopRun is idempotent: 202 with the row's status whatever it is. A run the caller cannot see is NOT_FOUND.
func (c *ChatController) HandleStopRun(ctx *gin.Context) {
	runID, err := uuid.Parse(ctx.Param(PathParamRunID))
	if err != nil {
		httpx.Fail(ctx, errors.ErrNotFound)
		return
	}
	status, err := c.chat.Stop(ctx.Request.Context(), runID)
	httpx.Respond(ctx, http.StatusAccepted, dto.RunStopAccepted{RunID: runID, Status: string(status)}, err)
}
