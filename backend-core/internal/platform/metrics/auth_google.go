package metrics

import "github.com/prometheus/client_golang/prometheus"

// Outcomes of one Google sign-in callback. The set is fixed so an email, a sub or an error text can never become a label.
const (
	AuthGoogleSuccess         = "success"
	AuthGoogleStateInvalid    = "state_invalid"
	AuthGoogleNonceMismatch   = "nonce_mismatch"
	AuthGoogleExchangeFailed  = "exchange_failed"
	AuthGoogleUnverifiedEmail = "unverified_email"
	AuthGoogleNotInvited      = "not_invited"
	AuthGoogleSubMismatch     = "sub_mismatch"
	AuthGoogleAdminRefused    = "admin_refused"
	AuthGoogleNoLiveOrg       = "no_live_org"
	AuthGoogleError           = "error"

	authGoogleLoginName = "core_auth_google_login_total"
)

func (m *Metrics) addAuthGoogle() {
	m.authGoogleLogin = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: authGoogleLoginName, Help: "Google sign-in callbacks by outcome.",
	}, []string{labelOutcome})
	m.registry.MustRegister(m.authGoogleLogin)
}

// ObserveAuthGoogleLogin counts one callback; an outcome outside the fixed set counts as error.
func (m *Metrics) ObserveAuthGoogleLogin(outcome string) {
	switch outcome {
	case AuthGoogleSuccess, AuthGoogleStateInvalid, AuthGoogleNonceMismatch, AuthGoogleExchangeFailed, AuthGoogleUnverifiedEmail,
		AuthGoogleNotInvited, AuthGoogleSubMismatch, AuthGoogleAdminRefused, AuthGoogleNoLiveOrg, AuthGoogleError:
	default:
		outcome = AuthGoogleError
	}
	m.authGoogleLogin.WithLabelValues(outcome).Inc()
}
