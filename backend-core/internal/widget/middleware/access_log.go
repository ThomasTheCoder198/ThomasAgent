package middleware

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

const fieldWidgetID = "widget_id"

// LogAccess preserves the shared HTTP log fields and adds only a server-resolved widget id. Requests refused before
// lookup carry an empty id; logging must never spend a database lookup or trust an unverified claim to fill it.
func LogAccess(log *slog.Logger) gin.HandlerFunc {
	access := httpx.LogAccess(slog.New(widgetLogHandler{log.Handler()}))
	return func(c *gin.Context) {
		c.Request = c.Request.WithContext(model.WithRequestWidget(c.Request.Context()))
		access(c)
	}
}

type widgetLogHandler struct{ slog.Handler }

func (h widgetLogHandler) Handle(ctx context.Context, record slog.Record) error {
	record.AddAttrs(slog.String(fieldWidgetID, model.RequestWidgetID(ctx)))
	return h.Handler.Handle(ctx, record)
}

func (h widgetLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return widgetLogHandler{h.Handler.WithAttrs(attrs)}
}

func (h widgetLogHandler) WithGroup(name string) slog.Handler {
	return widgetLogHandler{h.Handler.WithGroup(name)}
}
