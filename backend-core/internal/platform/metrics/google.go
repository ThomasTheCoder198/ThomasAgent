package metrics

import "github.com/prometheus/client_golang/prometheus"

// Outcomes of one KB source sync (M5 R13). The set is fixed so a Drive file id can never become a label.
const (
	GoogleSyncUnchanged    = "unchanged"
	GoogleSyncImported     = "imported"
	GoogleSyncAuthRequired = "auth_required"
	GoogleSyncFailed       = "failed"
	GoogleSyncMissing      = "missing"
	GoogleSyncBusy         = "busy"

	googleSyncName = "core_google_sync_total"
)

func (m *Metrics) addGoogle() {
	m.googleSync = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: googleSyncName, Help: "Google KB source syncs by outcome.",
	}, []string{labelOutcome})
	m.registry.MustRegister(m.googleSync)
}

// ObserveGoogleSync counts one source sync; an outcome outside the fixed set counts as failed.
func (m *Metrics) ObserveGoogleSync(outcome string) {
	switch outcome {
	case GoogleSyncUnchanged, GoogleSyncImported, GoogleSyncAuthRequired, GoogleSyncFailed, GoogleSyncMissing, GoogleSyncBusy:
	default:
		outcome = GoogleSyncFailed
	}
	m.googleSync.WithLabelValues(outcome).Inc()
}
