package util

import (
	"net/http"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
)

// The browser holds two cookies: the HttpOnly session token and a readable CSRF token
// that the frontend echoes in CSRFHeader on unsafe methods.
const (
	SessionCookie = "thomas_session"
	CSRFCookie    = "thomas_csrf"
	CSRFHeader    = "X-CSRF-Token"
	cookiePath    = "/"
	// LoginNonceCookie binds a Google sign-in to the browser that started it (login CSRF). Its path covers only the
	// Google routes, so no other request carries it.
	LoginNonceCookie     = "thomas_login_nonce"
	loginNonceCookiePath = "/api/v1/auth/google"
)

func SetSessionCookies(res http.ResponseWriter, session model.IssuedSession, secure bool) {
	http.SetCookie(res, &http.Cookie{
		Name:     SessionCookie,
		Value:    session.Token,
		Path:     cookiePath,
		Expires:  session.ExpiresAt,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	http.SetCookie(res, &http.Cookie{
		Name:     CSRFCookie,
		Value:    session.CSRFToken,
		Path:     cookiePath,
		Expires:  session.ExpiresAt,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearSessionCookies expires both cookies, so the frontend proxy sees no session and redirects to login.
func ClearSessionCookies(res http.ResponseWriter, secure bool) {
	for _, name := range []string{SessionCookie, CSRFCookie} {
		http.SetCookie(res, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     cookiePath,
			MaxAge:   -1,
			HttpOnly: name == SessionCookie,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		})
	}
}

// SetLoginNonceCookie stores the nonce of a started Google sign-in for maxAge, the lifetime of its server state.
func SetLoginNonceCookie(res http.ResponseWriter, nonce string, maxAge time.Duration, secure bool) {
	http.SetCookie(res, &http.Cookie{
		Name:     LoginNonceCookie,
		Value:    nonce,
		Path:     loginNonceCookiePath,
		MaxAge:   int(maxAge.Seconds()),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearLoginNonceCookie removes the nonce; the callback calls it on every outcome.
func ClearLoginNonceCookie(res http.ResponseWriter, secure bool) {
	http.SetCookie(res, &http.Cookie{
		Name:     LoginNonceCookie,
		Value:    "",
		Path:     loginNonceCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}
