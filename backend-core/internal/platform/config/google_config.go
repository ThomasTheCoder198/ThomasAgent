package config

import (
	"errors"
	"net/url"
	"time"
)

// GoogleConfig is the Google Drive connection of an org (M5 5.4, R11). Google stays off until the owner supplies an
// OAuth client: ClientID and ClientSecret are the switch, and the routes then answer GOOGLE_NOT_CONNECTED with a
// config-off detail. ClientSecret belongs in .env; everything else has a YAML default.
type GoogleConfig struct {
	ClientID     string `env:"CLIENT_ID"`
	ClientSecret string `env:"CLIENT_SECRET"`
	// RedirectURL is registered with Google and points at the web origin; Next forwards it to core's callback.
	RedirectURL string `env:"REDIRECT_URL"`
	// LoginRedirectURL is the redirect URI of member sign-in; it also points at the web origin. Empty turns the login off
	// while Drive stays on.
	LoginRedirectURL string `env:"LOGIN_REDIRECT_URL"`
	// ConnectedURL is the popup page the callback sends the browser to once it has a verdict.
	ConnectedURL string `env:"CONNECTED_URL"`
	// PickerAPIKey and AppID are public by design (the browser needs them to open the Google Picker).
	PickerAPIKey  string        `env:"PICKER_API_KEY"`
	AppID         string        `env:"APP_ID"`
	OAuthStateTTL time.Duration `env:"OAUTH_STATE_TTL"`
	// RefreshSkew: an access token this close to its expiry is refreshed before use.
	RefreshSkew  time.Duration `env:"REFRESH_SKEW"`
	SyncInterval time.Duration `env:"SYNC_INTERVAL"`
	SyncBatch    int           `env:"SYNC_BATCH"`
	SyncTimeout  time.Duration `env:"SYNC_TIMEOUT"`
	// ImportTimeout bounds one Drive read plus ragx import and is how long the per-org import lock lives.
	ImportTimeout time.Duration `env:"IMPORT_TIMEOUT"`
	// HTTPTimeout bounds each call to Google's token, userinfo and Drive endpoints.
	HTTPTimeout time.Duration `env:"HTTP_TIMEOUT"`
}

// Configured reports whether the owner supplied an OAuth client.
func (c GoogleConfig) Configured() bool { return c.ClientID != "" && c.ClientSecret != "" }

// LoginEnabled reports whether invited members can sign in with Google: an OAuth client and a login redirect URI.
func (c GoogleConfig) LoginEnabled() bool { return c.Configured() && c.LoginRedirectURL != "" }

// validateLoginRedirect accepts an empty URL (login off) or an absolute one.
func (c GoogleConfig) validateLoginRedirect() []error {
	if c.LoginRedirectURL == "" {
		return nil
	}
	if parsed, err := url.Parse(c.LoginRedirectURL); err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return []error{errors.New("CORE_GOOGLE_LOGIN_REDIRECT_URL must be an absolute URL")}
	}
	return nil
}

func (c GoogleConfig) validate() []error {
	var errs []error
	if (c.ClientID == "") != (c.ClientSecret == "") {
		errs = append(errs, errors.New("CORE_GOOGLE_CLIENT_ID and CORE_GOOGLE_CLIENT_SECRET must be set together"))
	}
	for key, value := range map[string]string{"REDIRECT_URL": c.RedirectURL, "CONNECTED_URL": c.ConnectedURL} {
		if parsed, err := url.Parse(value); err != nil || !parsed.IsAbs() || parsed.Host == "" {
			errs = append(errs, errors.New("CORE_GOOGLE_"+key+" must be an absolute URL"))
		}
	}
	errs = append(errs, c.validateLoginRedirect()...)
	if c.SyncBatch < 1 {
		errs = append(errs, errors.New("CORE_GOOGLE_SYNC_BATCH must be >= 1"))
	}
	for key, value := range map[string]time.Duration{
		"OAUTH_STATE_TTL": c.OAuthStateTTL, "REFRESH_SKEW": c.RefreshSkew, "SYNC_INTERVAL": c.SyncInterval,
		"SYNC_TIMEOUT": c.SyncTimeout, "IMPORT_TIMEOUT": c.ImportTimeout, "HTTP_TIMEOUT": c.HTTPTimeout,
	} {
		if value <= 0 {
			errs = append(errs, errors.New("CORE_GOOGLE_"+key+" must be > 0"))
		}
	}
	return errs
}
