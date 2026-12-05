package config

import (
	"errors"
	"time"
)

// MailConfig is the outgoing SMTP relay (spec 2026-12-05 §7.3). Mail stays off until the owner supplies a host and a
// sender: Enabled is the switch, so an invite is still created and the owner copies the login link by hand.
// Password is a secret and belongs in .env only; config.yaml never carries it.
type MailConfig struct {
	Host     string `env:"HOST"`
	Port     int    `env:"PORT"`
	Username string `env:"USERNAME"`
	Password string `env:"PASSWORD"`
	// From is the envelope and header sender address.
	From string `env:"FROM"`
	// Timeout bounds one SMTP dial plus delivery.
	Timeout time.Duration `env:"TIMEOUT"`
	// DevPlaintextHosts lists the only hosts the mailer may talk to without STARTTLS (a local catcher such as Mailpit).
	// Every other host must offer STARTTLS; there is no silent fallback to plaintext.
	DevPlaintextHosts []string `env:"DEV_PLAINTEXT_HOSTS" envSeparator:","`
}

// Enabled reports whether invitations can be sent.
func (c MailConfig) Enabled() bool { return c.Host != "" && c.From != "" }

// validate names a key in every message and never echoes a value, so the password cannot reach logs.
func (c MailConfig) validate() []error {
	var errs []error
	if c.Port < 1 || c.Port > maxTCPPort {
		errs = append(errs, errors.New("CORE_SMTP_PORT must be 1..65535"))
	}
	if c.Timeout <= 0 {
		errs = append(errs, errors.New("CORE_SMTP_TIMEOUT must be > 0"))
	}
	if (c.Host == "") != (c.From == "") {
		errs = append(errs, errors.New("CORE_SMTP_HOST and CORE_SMTP_FROM must be set together"))
	}
	return errs
}

const maxTCPPort = 65535
