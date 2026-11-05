package config

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	widgetTestKey   = "widget-test-key-with-at-least-32-characters-x"
	widgetTestOther = "widget-other-key-with-at-least-32-characters"
)

func enableWidget(t *testing.T) {
	t.Helper()
	setRequired(t)
	t.Setenv("CORE_WIDGET_ENABLED", "true")
	t.Setenv("CORE_WIDGET_TOKEN_KEY", widgetTestKey)
	t.Setenv("CORE_WIDGET_LIMITER_KEY", widgetTestOther)
}

func TestLoad_WidgetDefaults(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err, "a disabled widget needs no secrets")
	w := cfg.Widget
	require.False(t, w.Enabled)
	require.Equal(t, ":8085", w.ListenAddr)
	require.Equal(t, "http://localhost:8085", w.PublicOrigin)
	require.Equal(t, "thomas-core-widget", w.TokenIssuer)
	require.Equal(t, 15*time.Minute, w.TokenTTL)
	require.Equal(t, []string{"localhost", "127.0.0.1"}, w.DevHTTPHosts)
	require.Equal(t, 20, w.ConversationsListLimit)
	require.Equal(t, 20, w.MaxOrigins)
	require.Equal(t, 10, w.SessionPerIPPerMinute)
	require.Equal(t, 6, w.MessagesPerVisitorPerMinute)
	require.Equal(t, 200, w.MessagesPerVisitorPerDay)
	require.Equal(t, 30, w.MessagesPerIPPerMinute)
	require.Equal(t, 20, w.ToolCallsPerVisitorPerHour)
	require.Equal(t, 400, w.SnippetMaxRunes)
	require.Equal(t, 2160*time.Hour, w.RetentionDefault)
	require.Equal(t, 24*time.Hour, w.PurgeInterval)
	require.Equal(t, 500, w.PurgeBatch)
	require.Equal(t, 280, w.MaxGreetingRunes)
}

func TestLoad_WidgetEnvOverrides(t *testing.T) {
	enableWidget(t)
	t.Setenv("CORE_WIDGET_PUBLIC_ORIGIN", "https://widget.example.com")
	t.Setenv("CORE_WIDGET_LISTEN_ADDR", ":9999")
	t.Setenv("CORE_WIDGET_CONVERSATIONS_LIST_LIMIT", "7")
	t.Setenv("CORE_WIDGET_MESSAGES_PER_IP_PER_MINUTE", "5")
	t.Setenv("CORE_WIDGET_DEV_HTTP_HOSTS", "localhost")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 7, cfg.Widget.ConversationsListLimit)
	require.True(t, cfg.Widget.Enabled)
	require.Equal(t, "https://widget.example.com", cfg.Widget.PublicOrigin)
	require.Equal(t, ":9999", cfg.Widget.ListenAddr)
	require.Equal(t, 5, cfg.Widget.MessagesPerIPPerMinute)
	require.Equal(t, []string{"localhost"}, cfg.Widget.DevHTTPHosts)
	require.Equal(t, widgetTestKey, cfg.Widget.TokenKey)
}

func TestLoad_WidgetRejectsBadSecretsWhenEnabled(t *testing.T) {
	for _, test := range []struct{ name, tokenKey, limiterKey, wantKey string }{
		{"missing token key", "", widgetTestOther, "CORE_WIDGET_TOKEN_KEY"},
		{"short token key", "short-token-key", widgetTestOther, "CORE_WIDGET_TOKEN_KEY"},
		{"missing limiter key", widgetTestKey, "", "CORE_WIDGET_LIMITER_KEY"},
		{"short limiter key", widgetTestKey, "short-limiter-key", "CORE_WIDGET_LIMITER_KEY"},
	} {
		t.Run(test.name, func(t *testing.T) {
			enableWidget(t)
			t.Setenv("CORE_WIDGET_TOKEN_KEY", test.tokenKey)
			t.Setenv("CORE_WIDGET_LIMITER_KEY", test.limiterKey)
			_, err := Load()
			require.ErrorContains(t, err, test.wantKey)
			require.ErrorContains(t, err, "at least 32")
			if test.tokenKey != "" {
				require.NotContains(t, err.Error(), test.tokenKey, "a key value must never reach an error")
			}
			if test.limiterKey != "" {
				require.NotContains(t, err.Error(), test.limiterKey, "a key value must never reach an error")
			}
		})
	}
}

func TestLoad_WidgetSecretsNotCheckedWhenDisabled(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_WIDGET_TOKEN_KEY", "short")
	_, err := Load()
	require.NoError(t, err)
}

func TestLoad_WidgetRejectsBadPublicOrigin(t *testing.T) {
	for _, origin := range []string{
		"widget.example.com", "ftp://widget.example.com", "https://widget.example.com/path",
		"https://widget.example.com?x=1", "https://user@widget.example.com", "https://",
	} {
		t.Run(origin, func(t *testing.T) {
			enableWidget(t)
			t.Setenv("CORE_WIDGET_PUBLIC_ORIGIN", origin)
			_, err := Load()
			require.ErrorContains(t, err, "CORE_WIDGET_PUBLIC_ORIGIN")
		})
	}
}

func TestLoad_WidgetRejectsNonPositiveLimits(t *testing.T) {
	for _, key := range []string{
		"CONVERSATIONS_LIST_LIMIT", "MAX_ORIGINS", "SESSION_PER_IP_PER_MINUTE", "MESSAGES_PER_VISITOR_PER_MINUTE", "MESSAGES_PER_VISITOR_PER_DAY",
		"MESSAGES_PER_IP_PER_MINUTE", "TOOL_CALLS_PER_VISITOR_PER_HOUR", "SNIPPET_MAX_RUNES", "PURGE_BATCH",
		"MAX_GREETING_RUNES", "TOKEN_TTL", "RETENTION_DEFAULT", "PURGE_INTERVAL",
	} {
		t.Run(key, func(t *testing.T) {
			setRequired(t)
			value := "0"
			if strings.HasSuffix(key, "TTL") || strings.HasSuffix(key, "DEFAULT") || strings.HasSuffix(key, "INTERVAL") {
				value = "0s"
			}
			t.Setenv("CORE_WIDGET_"+key, value)
			_, err := Load()
			require.ErrorContains(t, err, "CORE_WIDGET_"+key)
		})
	}
}
