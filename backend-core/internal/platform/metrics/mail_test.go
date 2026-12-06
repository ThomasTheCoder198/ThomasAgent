package metrics

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestObserveMailDelivery_CountsAndBoundsOutcomes(t *testing.T) {
	m := New(testHTTPBuckets, testLLMBuckets)
	m.ObserveMailDelivery("smtp", MailOutcomeSent, 250*time.Millisecond)
	m.ObserveMailDelivery("smtp", "unexpected_value", time.Second)
	m.ObserveMailDelivery("", MailOutcomeFailed, time.Second)

	require.InDelta(t, 1, testutil.ToFloat64(m.mailDeliveries.WithLabelValues("smtp", MailOutcomeSent)), 0)
	require.InDelta(t, 1, testutil.ToFloat64(m.mailDeliveries.WithLabelValues("smtp", MailOutcomeError)), 0)
	require.InDelta(t, 1, testutil.ToFloat64(m.mailDeliveries.WithLabelValues(mailProviderUnknown, MailOutcomeFailed)), 0)
	body := scrape(t, m)
	require.Contains(t, body, `core_mail_deliveries_total{outcome="sent",provider="smtp"} 1`)
	require.Contains(t, body, `core_mail_delivery_duration_seconds_count{outcome="sent",provider="smtp"} 1`)
}
