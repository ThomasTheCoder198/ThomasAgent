package httpx

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const (
	attrHTTPMethod     = "http.request.method"
	attrHTTPRoute      = "http.route"
	attrHTTPStatusCode = "http.response.status_code"
	attrRequestID      = "request_id"
	attrSpanKind       = "openinference.span.kind"
	spanKindChain      = "CHAIN"
	spanNameSeparator  = " "
)

// TraceAttribute adds a constant attribute to the span TraceRequests opened, so a route can say which channel it serves.
// Without a span (no tracer) it does nothing.
func TraceAttribute(key, value string) Middleware {
	return func(c *gin.Context) {
		trace.SpanFromContext(c.Request.Context()).SetAttributes(attribute.String(key, value))
		c.Next()
	}
}

// TraceRequests opens the server span of the routes that mount it (plan M2b B2-4: only the chat route). The span is
// named by method and contract route, never by the raw path. A nil tracer passes through.
func TraceRequests(tracer trace.Tracer) Middleware {
	return func(c *gin.Context) {
		if tracer == nil {
			c.Next()
			return
		}
		route := RoutePattern(c)
		ctx, span := tracer.Start(c.Request.Context(), c.Request.Method+spanNameSeparator+route,
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(
				attribute.String(attrHTTPMethod, c.Request.Method), attribute.String(attrHTTPRoute, route),
				attribute.String(attrRequestID, requestid.FromContext(c.Request.Context())),
				attribute.String(attrSpanKind, spanKindChain),
			))
		defer span.End()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		status := c.Writer.Status()
		span.SetAttributes(attribute.Int(attrHTTPStatusCode, status))
		if status >= http.StatusInternalServerError {
			span.SetStatus(codes.Error, http.StatusText(status))
		}
	}
}
