package metrics

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGoogleSyncCounterHasBoundedOutcomes(t *testing.T) {
	m := New([]float64{0.1, 1}, []float64{0.1, 1})
	for _, outcome := range []string{GoogleSyncUnchanged, GoogleSyncImported, GoogleSyncImported, GoogleSyncAuthRequired, GoogleSyncFailed, GoogleSyncMissing, GoogleSyncBusy, "a-drive-file-id"} {
		m.ObserveGoogleSync(outcome)
	}
	r := httptest.NewRecorder()
	m.Handler().ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	require.Contains(t, r.Body.String(), `core_google_sync_total{outcome="imported"} 2`)
	require.Contains(t, r.Body.String(), `core_google_sync_total{outcome="unchanged"} 1`)
	require.Contains(t, r.Body.String(), `core_google_sync_total{outcome="failed"} 2`, "an unknown outcome counts as failed")
	require.NotContains(t, r.Body.String(), "a-drive-file-id")
}
