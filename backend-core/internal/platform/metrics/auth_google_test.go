package metrics

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthGoogleLoginCounterHasBoundedOutcomes(t *testing.T) {
	m := New([]float64{0.1, 1}, []float64{0.1, 1})
	for _, outcome := range []string{AuthGoogleSuccess, AuthGoogleSuccess, AuthGoogleNotInvited, "someone@example.test"} {
		m.ObserveAuthGoogleLogin(outcome)
	}
	r := httptest.NewRecorder()
	m.Handler().ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	require.Contains(t, r.Body.String(), `core_auth_google_login_total{outcome="success"} 2`)
	require.Contains(t, r.Body.String(), `core_auth_google_login_total{outcome="not_invited"} 1`)
	require.Contains(t, r.Body.String(), `core_auth_google_login_total{outcome="error"} 1`, "an unknown outcome counts as error")
	require.NotContains(t, r.Body.String(), "someone@example.test")
}
