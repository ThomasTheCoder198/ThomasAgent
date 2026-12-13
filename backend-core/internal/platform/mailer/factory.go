package mailer

import (
	"context"
	"fmt"
	"strings"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mailer/smtp"
)

// ProviderSMTP is the CORE_MAIL_PROVIDER value of the SMTP transport (the config.yaml default).
const ProviderSMTP = "smtp"

// ProviderFactory constructs one provider's Mailer from typed MailConfig.
type ProviderFactory func(cfg config.MailConfig) (Mailer, error)

// Provider is what the registry knows about one transport: how to build it and when the owner has configured it.
type Provider struct {
	New        ProviderFactory
	Configured func(cfg config.MailConfig) bool
}

// Registry maps a CORE_MAIL_PROVIDER value to its provider. Adding SendGrid or SES later is one new subpackage plus one
// entry in DefaultRegistry, with no change to callers.
type Registry map[string]Provider

// DefaultRegistry lists the providers shipped with core. It builds a fresh map each call so no package-level state
// can be mutated.
func DefaultRegistry() Registry {
	return Registry{
		ProviderSMTP: {
			New: func(cfg config.MailConfig) (Mailer, error) {
				m, err := smtp.NewSMTPMailer(cfg)
				if err != nil {
					return nil, err
				}
				return m, nil
			},
			Configured: smtp.Configured,
		},
	}
}

// NormalizeProvider is the canonical form of a CORE_MAIL_PROVIDER value (also the metrics label).
func NormalizeProvider(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// Validate reports a startup config error when name is not a registered provider.
func (r Registry) Validate(name string) error {
	if _, ok := r[NormalizeProvider(name)]; !ok {
		return fmt.Errorf("CORE_MAIL_PROVIDER %q: %w", name, errors.ErrMailProviderUnknown)
	}
	return nil
}

// New builds the configured provider's Mailer. Every message is validated before it reaches the provider.
func (r Registry) New(cfg config.MailConfig) (Mailer, error) {
	if err := r.Validate(cfg.Provider); err != nil {
		return nil, err
	}
	inner, err := r[NormalizeProvider(cfg.Provider)].New(cfg)
	if err != nil {
		return nil, err
	}
	return validatedMailer{inner: inner}, nil
}

// Enabled reports whether the selected provider is registered and configured; with mail off, invitations are stored
// as not_configured and nothing is queued.
func (r Registry) Enabled(cfg config.MailConfig) bool {
	provider, ok := r[NormalizeProvider(cfg.Provider)]
	return ok && provider.Configured(cfg)
}

// Enabled reports whether the shipped provider named by cfg.Provider is configured.
func Enabled(cfg config.MailConfig) bool { return DefaultRegistry().Enabled(cfg) }

// New builds the Mailer for cfg.Provider from the shipped providers.
func New(cfg config.MailConfig) (Mailer, error) { return DefaultRegistry().New(cfg) }

// ValidateProvider verifies at startup that CORE_MAIL_PROVIDER names a shipped provider.
func ValidateProvider(name string) error { return DefaultRegistry().Validate(name) }

// validatedMailer is the single place a Message is validated, so every provider gets the same guarantee.
type validatedMailer struct {
	inner Mailer
}

func (v validatedMailer) Send(ctx context.Context, m Message) error {
	if err := m.Validate(); err != nil {
		return err
	}
	return v.inner.Send(ctx, m)
}
