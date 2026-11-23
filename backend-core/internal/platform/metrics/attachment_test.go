package metrics

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAttachmentRequestCounterHasBoundedLabels(t *testing.T) {
	m := New([]float64{0.1, 1}, []float64{0.1, 1})
	for _, call := range [][2]string{
		{AttachmentRoutePresign, AttachmentOutcomeOK}, {AttachmentRoutePresign, AttachmentOutcomeOK},
		{AttachmentRouteSaveToKB, AttachmentOutcomeError}, {"/orgs/org-a/conversations/c1/attachments", "a-user-id"},
	} {
		m.ObserveAttachmentRequest(call[0], call[1])
	}
	r := httptest.NewRecorder()
	m.Handler().ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	body := r.Body.String()
	require.Contains(t, body, `core_attachment_requests_total{outcome="ok",route="presign"} 2`)
	require.Contains(t, body, `core_attachment_requests_total{outcome="error",route="save_to_kb"} 1`)
	require.Contains(t, body, `core_attachment_requests_total{outcome="error",route="unknown"} 1`, "an unknown route or outcome is folded, never a label")
	require.NotContains(t, body, "org-a")
	require.NotContains(t, body, "a-user-id")
}
