package config

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

// WidgetConfig bounds the public widget (M7 R3, R6, R8, R18). It is off by default: the second listener, the
// purge job and the secret checks apply only when Enabled, so a stack without widget secrets keeps working.
type WidgetConfig struct {
	Enabled bool `env:"ENABLED"`
	// ListenAddr is the second listener that serves only the widget surface (no session or /api/v1 route).
	ListenAddr string `env:"LISTEN_ADDR"`
	// PublicOrigin is the browser-facing origin of that listener; the embed snippet and same-origin check use it.
	PublicOrigin string `env:"PUBLIC_ORIGIN"`
	// TokenKey signs visitor tokens; LimiterKey keys the HMAC of rate-limit identities. Both are secrets.
	TokenKey                    string        `env:"TOKEN_KEY"`
	TokenIssuer                 string        `env:"TOKEN_ISSUER"`
	TokenTTL                    time.Duration `env:"TOKEN_TTL"`
	LimiterKey                  string        `env:"LIMITER_KEY"`
	DevHTTPHosts                []string      `env:"DEV_HTTP_HOSTS" envSeparator:","`
	MaxOrigins                  int           `env:"MAX_ORIGINS"`
	SessionPerIPPerMinute       int           `env:"SESSION_PER_IP_PER_MINUTE"`
	MessagesPerVisitorPerMinute int           `env:"MESSAGES_PER_VISITOR_PER_MINUTE"`
	MessagesPerVisitorPerDay    int           `env:"MESSAGES_PER_VISITOR_PER_DAY"`
	MessagesPerIPPerMinute      int           `env:"MESSAGES_PER_IP_PER_MINUTE"`
	ToolCallsPerVisitorPerHour  int           `env:"TOOL_CALLS_PER_VISITOR_PER_HOUR"`
	SnippetMaxRunes             int           `env:"SNIPPET_MAX_RUNES"`
	RetentionDefault            time.Duration `env:"RETENTION_DEFAULT"`
	PurgeInterval               time.Duration `env:"PURGE_INTERVAL"`
	PurgeBatch                  int           `env:"PURGE_BATCH"`
	ConversationsListLimit      int           `env:"CONVERSATIONS_LIST_LIMIT"`
	MaxGreetingRunes            int           `env:"MAX_GREETING_RUNES"`
}

// validate names a key in every message and never echoes a value, so a bad secret cannot reach logs.
func (c WidgetConfig) validate() []error {
	errs := c.validatePositive()
	if !c.Enabled {
		return errs
	}
	if len(c.TokenKey) < MinimumSecretLength {
		errs = append(errs, fmt.Errorf("CORE_WIDGET_TOKEN_KEY must be at least %d characters when the widget is enabled", MinimumSecretLength))
	}
	if len(c.LimiterKey) < MinimumSecretLength {
		errs = append(errs, fmt.Errorf("CORE_WIDGET_LIMITER_KEY must be at least %d characters when the widget is enabled", MinimumSecretLength))
	}
	if !isAbsoluteOrigin(c.PublicOrigin) {
		errs = append(errs, errors.New("CORE_WIDGET_PUBLIC_ORIGIN must be an absolute http(s) origin without path or query"))
	}
	if c.ListenAddr == "" {
		errs = append(errs, errors.New("CORE_WIDGET_LISTEN_ADDR must not be empty when the widget is enabled"))
	}
	return errs
}

func (c WidgetConfig) validatePositive() []error {
	var errs []error
	for key, value := range map[string]int{
		"CONVERSATIONS_LIST_LIMIT":        c.ConversationsListLimit,
		"MAX_ORIGINS":                     c.MaxOrigins,
		"SESSION_PER_IP_PER_MINUTE":       c.SessionPerIPPerMinute,
		"MESSAGES_PER_VISITOR_PER_MINUTE": c.MessagesPerVisitorPerMinute,
		"MESSAGES_PER_VISITOR_PER_DAY":    c.MessagesPerVisitorPerDay,
		"MESSAGES_PER_IP_PER_MINUTE":      c.MessagesPerIPPerMinute,
		"TOOL_CALLS_PER_VISITOR_PER_HOUR": c.ToolCallsPerVisitorPerHour,
		"SNIPPET_MAX_RUNES":               c.SnippetMaxRunes,
		"PURGE_BATCH":                     c.PurgeBatch,
		"MAX_GREETING_RUNES":              c.MaxGreetingRunes,
	} {
		if value < 1 {
			errs = append(errs, errors.New("CORE_WIDGET_"+key+" must be >= 1"))
		}
	}
	for key, value := range map[string]time.Duration{
		"TOKEN_TTL": c.TokenTTL, "RETENTION_DEFAULT": c.RetentionDefault, "PURGE_INTERVAL": c.PurgeInterval,
	} {
		if value <= 0 {
			errs = append(errs, errors.New("CORE_WIDGET_"+key+" must be > 0"))
		}
	}
	return errs
}

// isAbsoluteOrigin accepts scheme://host[:port] only; the widget origin is compared and sent as a CSP source.
func isAbsoluteOrigin(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || !outbound.IsSupportedScheme(parsed.Scheme) || parsed.Hostname() == "" {
		return false
	}
	return parsed.User == nil && (parsed.Path == "" || parsed.Path == rootPath) && parsed.RawQuery == "" && parsed.Fragment == ""
}
