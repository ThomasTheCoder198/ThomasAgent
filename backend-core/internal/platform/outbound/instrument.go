package outbound

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const (
	TargetRagx = "ragx"
	// TargetLLM labels calls to model providers; Instrument strips X-Request-Id from them, always.
	TargetLLM = "llm"
	// TargetApp labels Custom App tool calls (a bounded label: never an app id or URL).
	TargetApp = "app"
	// TargetMCP labels MCP server calls (bounded: never a server slug, URL or tenant). Third parties never get X-Request-Id (R17).
	TargetMCP = "mcp"
	// TargetComposio labels Composio REST calls (bounded; third party, so no X-Request-Id: R17).
	TargetComposio = "composio"
	// TargetGoogle labels Google OAuth and Drive calls (bounded; third party, so no X-Request-Id: R17).
	TargetGoogle      = "google"
	HeaderRagxTraceID = "X-Ragx-Trace-Id"
)

// A ragx trace id comes from a response header; only the OpenTelemetry hex form reaches logs.
var ragxTraceID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func IsRagxTraceID(id string) bool { return ragxTraceID.MatchString(id) }

// Recorder is the part of the metrics registry the transport needs.
type Recorder interface {
	ObserveOutbound(target, outcome string, elapsed time.Duration)
}

type instrumentedTransport struct {
	next               http.RoundTripper
	target             string
	recorder           Recorder
	propagateRequestID bool
}

// Instrument records every round trip under target. Only the ragx and Custom App transports propagate X-Request-Id
// (R11: an App is the org's own service and its token carries the same rid); model providers never receive internal ids.
func Instrument(next http.RoundTripper, target string, rec Recorder, propagateRequestID bool) http.RoundTripper {
	return instrumentedTransport{next: next, target: target, recorder: rec, propagateRequestID: propagateRequestID}
}

func propagatesRequestID(target string) bool { return target == TargetRagx || target == TargetApp }

func (t instrumentedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	// Drop supplied IDs as well as context IDs at external provider boundaries.
	for key := range req.Header {
		if strings.EqualFold(key, requestid.Header) {
			delete(req.Header, key)
		}
	}
	if t.propagateRequestID && propagatesRequestID(t.target) {
		if id := requestid.FromContext(req.Context()); requestid.IsValid(id) {
			req.Header.Set(requestid.Header, id)
		}
	}
	start := time.Now()
	res, err := t.next.RoundTrip(req)
	if t.recorder != nil {
		outcome := metrics.OutcomeSuccess
		if err != nil || res.StatusCode >= http.StatusBadRequest {
			outcome = metrics.OutcomeError
		}
		t.recorder.ObserveOutbound(t.target, outcome, time.Since(start))
	}
	return res, err
}
