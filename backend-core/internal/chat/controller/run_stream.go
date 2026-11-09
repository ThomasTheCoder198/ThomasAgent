package controller

import (
	"context"
	stderrors "errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

// RunFollower is what the stream writer needs of a chat service: relay a run's events, and stop one nobody can read.
// The app's ChatService and the widget's public chat service both satisfy it (the consumer declares it, rule 2).
type RunFollower interface {
	Follow(ctx context.Context, run model.StartedRun, emit func(model.Event) error)
	Stop(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error)
}

// RunStreamer writes a started run to the client as UI Message Stream v1. One writer serves the app route and the
// public widget route, so the two can never frame a stream differently.
type RunStreamer struct {
	chat       RunFollower
	httpConfig config.HTTPConfig
}

func NewRunStreamer(chat RunFollower, httpConfig config.HTTPConfig) *RunStreamer {
	return &RunStreamer{chat: chat, httpConfig: httpConfig}
}

// FrameFilter rewrites one encoded chunk before it is sent; false drops it. The widget route uses it to send a visitor
// only what stored history would show.
type FrameFilter func(frame []byte) ([]byte, bool)

// Stream commits the SSE response and relays the run until it ends. headers are set before the status is committed, so
// a failed open takes them back and answers plain JSON instead.
func (s *RunStreamer) Stream(ctx *gin.Context, started model.StartedRun, headers map[string]string, filter ...FrameFilter) {
	requestCtx := ctx.Request.Context()
	ctx.Writer.Header().Set(uistream.HeaderName, uistream.HeaderValue)
	for name, value := range headers {
		ctx.Writer.Header().Set(name, value)
	}
	stream, err := httpx.NewEventStream(ctx.Writer, ctx.Request, s.httpConfig)
	if err != nil {
		ctx.Writer.Header().Del(uistream.HeaderName)
		for name := range headers {
			ctx.Writer.Header().Del(name)
		}
		s.abandon(requestCtx, started)
		httpx.Fail(ctx, err) // logs once; WriteError only logs when headers already went out
		return
	}
	defer stream.Close()
	encoder := uistream.NewEncoder(uistream.WithRequestID(requestid.FromContext(requestCtx)))
	s.chat.Follow(requestCtx, started, func(event model.Event) error {
		frames, err := encoder.Encode(event)
		if err != nil {
			return err
		}
		for _, frame := range frames {
			for _, keep := range filter {
				var ok bool
				if frame, ok = keep(frame); !ok {
					break
				}
			}
			if frame == nil {
				continue
			}
			if err := stream.Send(frame); err != nil {
				return err
			}
		}
		return nil
	})
	_ = stream.Send(uistream.DoneFrame)
}

// abandon stops a run nobody can read: the stream could not be opened, so no client will ever see it.
func (s *RunStreamer) abandon(requestCtx context.Context, run model.StartedRun) {
	_, _ = s.chat.Stop(context.WithoutCancel(requestCtx), run.RunID)
}

// DecodeBoundedBody reads a chat request body with the plain request timeout: the chat routes are outside
// LimitRequestDuration (their lifetime follows the run deadline), so without it a client could trickle a body forever.
// The deadline is lifted once the body is read; a timed-out read surfaces as the decoder's usual body-invalid error.
func DecodeBoundedBody(ctx *gin.Context, dst any, requestTimeout time.Duration, maxBodyBytes int64) error {
	reads := http.NewResponseController(ctx.Writer)
	if err := reads.SetReadDeadline(time.Now().Add(requestTimeout)); err != nil && !stderrors.Is(err, http.ErrNotSupported) {
		return errors.ErrInternalError.WithCause(fmt.Errorf("set chat body read deadline: %w", err))
	}
	if err := httpx.DecodeJSON(ctx.Writer, ctx.Request, dst, maxBodyBytes); err != nil {
		// Left in force: net/http drains an unread body before it answers, and a cleared deadline would let a
		// trickling client hold that drain open as well.
		return err
	}
	if err := reads.SetReadDeadline(time.Time{}); err != nil && !stderrors.Is(err, http.ErrNotSupported) {
		return errors.ErrInternalError.WithCause(fmt.Errorf("clear chat body read deadline: %w", err))
	}
	return nil
}
