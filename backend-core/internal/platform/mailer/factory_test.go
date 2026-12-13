package mailer

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

func TestNew_PicksSMTPAndRejectsUnknownProvider(t *testing.T) {
	base := config.MailConfig{Host: "127.0.0.1", Port: 1025, From: "noreply@example.test", Timeout: time.Second}

	for _, provider := range []string{"smtp", " SMTP "} {
		cfg := base
		cfg.Provider = provider
		m, err := New(cfg)
		require.NoError(t, err)
		require.NotNil(t, m)
		require.NoError(t, ValidateProvider(provider))

		// The factory wrapper enforces Message.Validate before touching transport.
		err = m.Send(t.Context(), Message{To: "bad", Subject: "s", Text: "t"})
		require.ErrorIs(t, err, errors.ErrMailMessageInvalid)
	}

	// An empty value is not defaulted here: config.yaml carries the default, so an empty provider is a startup error.
	for _, unknown := range []string{"", "sendgrid", "ses", "unknown"} {
		cfg := base
		cfg.Provider = unknown
		m, err := New(cfg)
		require.Nil(t, m)
		require.ErrorIs(t, err, errors.ErrMailProviderUnknown)
		require.ErrorContains(t, err, "CORE_MAIL_PROVIDER")
		require.ErrorIs(t, ValidateProvider(unknown), errors.ErrMailProviderUnknown)
	}
}

func TestNew_ValidatesProviderConfigAtStartup(t *testing.T) {
	_, err := New(config.MailConfig{Provider: ProviderSMTP, Host: "127.0.0.1", Port: 1025, From: "not an address"})
	require.ErrorIs(t, err, errors.ErrMailMessageInvalid)
}

type recordingProvider struct{ sent []Message }

func (p *recordingProvider) Send(_ context.Context, m Message) error {
	p.sent = append(p.sent, m)
	return nil
}

// A new provider is one registry entry: callers (New, Validate, Send) need no change.
func TestRegistry_AddingAProviderNeedsOnlyAnEntry(t *testing.T) {
	provider := &recordingProvider{}
	registry := DefaultRegistry()
	registry["fake"] = Provider{
		New:        func(config.MailConfig) (Mailer, error) { return provider, nil },
		Configured: func(config.MailConfig) bool { return true },
	}

	m, err := registry.New(config.MailConfig{Provider: "fake"})
	require.NoError(t, err)
	require.NoError(t, m.Send(t.Context(), Message{To: "a@example.test", Subject: "s", Text: "t"}))
	require.Len(t, provider.sent, 1)

	require.ErrorIs(t, m.Send(t.Context(), Message{To: "bad", Subject: "s", Text: "t"}), errors.ErrMailMessageInvalid)
	require.Len(t, provider.sent, 1, "an invalid message never reaches the provider")

	_, shippedOnly := DefaultRegistry()["fake"]
	require.False(t, shippedOnly, "DefaultRegistry builds a fresh map, so tests cannot leak entries")
}

func TestEnabled_AsksTheSelectedProvider(t *testing.T) {
	smtpOn := config.MailConfig{Provider: ProviderSMTP, Host: "smtp.example.test", From: "noreply@example.test"}
	require.True(t, Enabled(smtpOn))
	require.True(t, Enabled(config.MailConfig{Provider: " SMTP ", Host: smtpOn.Host, From: smtpOn.From}), "the provider name is normalized")
	require.False(t, Enabled(config.MailConfig{Provider: ProviderSMTP}), "SMTP needs a host and a sender")
	require.False(t, Enabled(config.MailConfig{Provider: "unknown", Host: smtpOn.Host, From: smtpOn.From}), "an unregistered provider is never enabled")

	registry := DefaultRegistry()
	registry["fake"] = Provider{Configured: func(cfg config.MailConfig) bool { return cfg.Username != "" }}
	require.True(t, registry.Enabled(config.MailConfig{Provider: "fake", Username: "key"}), "each provider decides for itself")
	require.False(t, registry.Enabled(config.MailConfig{Provider: "fake", Host: smtpOn.Host, From: smtpOn.From}))
}
