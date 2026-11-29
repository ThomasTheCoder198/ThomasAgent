package metrics

import "github.com/prometheus/client_golang/prometheus"

// Routes and outcomes of core_attachment_requests_total (M5 R13). Both sets are fixed, so no agent, user, conversation
// or attachment id can become a label.
const (
	AttachmentRouteContent  = "content"
	AttachmentRoutePresign  = "presign"
	AttachmentRouteConfirm  = "confirm"
	AttachmentRouteImage    = "image"
	AttachmentRouteGet      = "get"
	AttachmentRouteList     = "list"
	AttachmentRouteDelete   = "delete"
	AttachmentRouteSaveToKB = "save_to_kb"
	attachmentRouteUnknown  = "unknown"

	AttachmentOutcomeOK    = "ok"
	AttachmentOutcomeError = "error"

	attachmentRequestsName = "core_attachment_requests_total"
)

func (m *Metrics) addAttachment() {
	m.attachmentRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: attachmentRequestsName, Help: "Attachment API requests by route and outcome.",
	}, []string{labelRoute, labelOutcome})
	m.registry.MustRegister(m.attachmentRequests)
}

// ObserveAttachmentRequest counts one attachment API request; a route outside the fixed set counts as unknown and an
// outcome outside it as error.
func (m *Metrics) ObserveAttachmentRequest(route, outcome string) {
	switch route {
	case AttachmentRouteContent, AttachmentRouteImage, AttachmentRoutePresign, AttachmentRouteConfirm, AttachmentRouteGet, AttachmentRouteList, AttachmentRouteDelete, AttachmentRouteSaveToKB:
	default:
		route = attachmentRouteUnknown
	}
	if outcome != AttachmentOutcomeOK {
		outcome = AttachmentOutcomeError
	}
	m.attachmentRequests.WithLabelValues(route, outcome).Inc()
}
