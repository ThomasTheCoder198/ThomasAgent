// Package controller serves the chat stream, the stop endpoint and the steer endpoint (steer_controller.go).
package controller

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const (
	headerAcceptLanguage = "Accept-Language"
	// PathParamRunID is the :runId segment of the run routes.
	PathParamRunID = "runId"
)

type ChatController struct {
	chat         service.ChatService
	httpConfig   config.HTTPConfig
	maxBodyBytes int64
}

func NewChatController(chat service.ChatService, httpConfig config.HTTPConfig, maxBodyBytes int64) *ChatController {
	return &ChatController{chat: chat, httpConfig: httpConfig, maxBodyBytes: maxBodyBytes}
}

// HandleChat answers JSON errors until the run has begun, then streams UI Message Stream v1 (index R5). The run
// itself executes in `core worker`; this handler only starts it and relays its events.
func (c *ChatController) HandleChat(ctx *gin.Context) {
	var body dto.ChatRequest
	if err := c.decodeBody(ctx, &body); err != nil {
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
	// The header must be set before NewEventStream commits the status, so a failed open has to take it back.
	ctx.Writer.Header().Set(uistream.HeaderName, uistream.HeaderValue)
	stream, err := httpx.NewEventStream(ctx.Writer, ctx.Request, c.httpConfig)
	if err != nil {
		ctx.Writer.Header().Del(uistream.HeaderName)
		c.abandon(requestCtx, started)
		httpx.Fail(ctx, err) // logs once; WriteError only logs when headers already went out
		return
	}
	defer stream.Close()
	encoder := uistream.NewEncoder(uistream.WithRequestID(requestid.FromContext(requestCtx)))
	c.chat.Follow(requestCtx, started, func(event model.Event) error {
		frames, err := encoder.Encode(event)
		if err != nil {
			return err
		}
		for _, frame := range frames {
			if err := stream.Send(frame); err != nil {
				return err
			}
		}
		return nil
	})
	_ = stream.Send(uistream.DoneFrame)
}

// decodeBody bounds the body read with the plain request timeout: this route is outside LimitRequestDuration (its
// lifetime follows the run deadline), so without it a client could trickle a body forever. The deadline is lifted
// once the body is read; a timed-out read surfaces as the decoder's usual body-invalid error.
func (c *ChatController) decodeBody(ctx *gin.Context, dst *dto.ChatRequest) error {
	reads := http.NewResponseController(ctx.Writer)
	if err := reads.SetReadDeadline(time.Now().Add(c.httpConfig.RequestTimeout)); err != nil && !stderrors.Is(err, http.ErrNotSupported) {
		return errors.ErrInternalError.WithCause(fmt.Errorf("set chat body read deadline: %w", err))
	}
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, dst, c.maxBodyBytes); err != nil {
		// Left in force: net/http drains an unread body before it answers, and a cleared deadline would let a
		// trickling client hold that drain open as well.
		return err
	}
	if err := reads.SetReadDeadline(time.Time{}); err != nil && !stderrors.Is(err, http.ErrNotSupported) {
		return errors.ErrInternalError.WithCause(fmt.Errorf("clear chat body read deadline: %w", err))
	}
	return nil
}

// abandon stops a run nobody can read: the stream could not be opened, so no client will ever see it.
func (c *ChatController) abandon(requestCtx context.Context, run model.StartedRun) {
	_, _ = c.chat.Stop(context.WithoutCancel(requestCtx), run.RunID)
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
