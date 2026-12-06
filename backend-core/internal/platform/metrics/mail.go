package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Outcomes of one mail delivery run in the generic delivery pipeline. The set is fixed so an email address, subject
// or raw error text can never become a metric label.
const (
	MailOutcomeSent        = "sent"
	MailOutcomeAlreadySent = "already_sent"
	MailOutcomeInProgress  = "in_progress"
	MailOutcomeSkipped     = "skipped"
	MailOutcomeRetry       = "will_retry"
	MailOutcomeFailed      = "failed"
	MailOutcomeError       = "error"
	mailProviderUnknown    = "unknown"

	mailDeliveriesName       = "core_mail_deliveries_total"
	mailDeliveryDurationName = "core_mail_delivery_duration_seconds"
)

func (m *Metrics) addMail(buckets []float64) {
	m.mailDeliveries = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: mailDeliveriesName, Help: "Mail deliveries handled by provider and outcome.",
	}, []string{labelProvider, labelOutcome})
	m.mailDeliveryDur = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: mailDeliveryDurationName, Help: "Mail delivery handler duration in seconds, by provider and outcome.", Buckets: buckets,
	}, []string{labelProvider, labelOutcome})
	m.registry.MustRegister(m.mailDeliveries, m.mailDeliveryDur)
}

// ObserveMailDelivery records one mail delivery pipeline execution; outcomes outside the fixed set normalize to error.
func (m *Metrics) ObserveMailDelivery(provider, outcome string, elapsed time.Duration) {
	if provider == "" {
		provider = mailProviderUnknown
	}
	switch outcome {
	case MailOutcomeSent, MailOutcomeAlreadySent, MailOutcomeInProgress, MailOutcomeSkipped, MailOutcomeRetry, MailOutcomeFailed:
	default:
		outcome = MailOutcomeError
	}
	m.mailDeliveries.WithLabelValues(provider, outcome).Inc()
	m.mailDeliveryDur.WithLabelValues(provider, outcome).Observe(elapsed.Seconds())
}
