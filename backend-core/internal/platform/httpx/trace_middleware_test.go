package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const tracedRequestID = "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"

func spanAttributes(span tracetest.SpanStub) map[attribute.Key]attribute.Value {
	out := map[attribute.Key]attribute.Value{}
	for _, kv := range span.Attributes {
		out[kv.Key] = kv.Value
	}
	return out
}

func TestTraceRequests_ServerSpanCarriesRouteStatusAndRequestID(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	var handlerSpan trace.SpanContext
	r := NewRouter(nil)
	r.POST("/api/v1/orgs/:orgId/chat", TraceRequests(provider.Tracer("test")), func(c *gin.Context) {
		handlerSpan = trace.SpanContextFromContext(c.Request.Context())
		c.Status(http.StatusOK)
	})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/orgs/org-a/chat", nil)
	req.Header.Set(requestid.Header, tracedRequestID)

	r.ServeHTTP(httptest.NewRecorder(), req)

	spans := exporter.GetSpans()
	require.Len(t, spans, 1)
	span := spans[0]
	require.Equal(t, "POST /api/v1/orgs/{orgId}/chat", span.Name)
	require.Equal(t, trace.SpanKindServer, span.SpanKind)
	require.Equal(t, span.SpanContext.SpanID(), handlerSpan.SpanID(), "the handler's context carries the span")
	attrs := spanAttributes(span)
	require.Equal(t, tracedRequestID, attrs["request_id"].AsString())
	require.Equal(t, "/api/v1/orgs/{orgId}/chat", attrs["http.route"].AsString())
	require.Equal(t, int64(http.StatusOK), attrs["http.response.status_code"].AsInt64())
}

func TestTraceRequests_NilTracerPassesThrough(t *testing.T) {
	r := NewRouter(nil)
	r.GET("/x", TraceRequests(nil), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", nil))
	require.Equal(t, http.StatusNoContent, w.Code)
}
