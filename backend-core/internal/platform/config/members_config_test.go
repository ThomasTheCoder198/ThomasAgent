package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMembersDefaults_InviteTTLIsTwoWeeksAndMailIsOff(t *testing.T) {
	setRequired(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 336*time.Hour, cfg.Members.InviteTTL)
	require.Equal(t, "http://localhost:3000", cfg.PublicWebURL)
	require.Equal(t, "smtp", cfg.Mail.Provider)
	require.Equal(t, 587, cfg.Mail.Port)
	require.False(t, cfg.Mail.Enabled(), "mail stays off until the owner supplies a host and a sender")
}

func TestMembersConfig_EnvOverridesTheDefaults(t *testing.T) {
	setRequired(t)
	t.Setenv("CORE_MEMBERS_INVITE_TTL", "48h")
	t.Setenv("CORE_PUBLIC_WEB_URL", "https://app.example.com")
	t.Setenv("CORE_MAIL_PROVIDER", "ses")
	t.Setenv("CORE_SMTP_HOST", "smtp.example.com")
	t.Setenv("CORE_SMTP_FROM", "noreply@example.com")
	t.Setenv("CORE_SMTP_USERNAME", "relay-user")
	t.Setenv("CORE_SMTP_PASSWORD", "relay-secret")
	t.Setenv("CORE_SMTP_DEV_PLAINTEXT_HOSTS", "mailpit,localhost")
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, 48*time.Hour, cfg.Members.InviteTTL)
	// The SMTP_ keys kept their names when the provider key joined the same struct.
	require.Equal(t, "smtp.example.com", cfg.Mail.Host)
	require.Equal(t, "relay-user", cfg.Mail.Username)
	require.Equal(t, "relay-secret", cfg.Mail.Password)
	require.Equal(t, []string{"mailpit", "localhost"}, cfg.Mail.DevPlaintextHosts)
	require.Equal(t, "https://app.example.com", cfg.PublicWebURL)
	require.Equal(t, "ses", cfg.Mail.Provider)
	require.True(t, cfg.Mail.Enabled())
}

func TestMembersConfig_RejectsBadValues(t *testing.T) {
	setRequired(t)
	for key, value := range map[string]string{
		"CORE_MEMBERS_INVITE_TTL": "0s",
		"CORE_PUBLIC_WEB_URL":     "not a url",
		"CORE_MAIL_PROVIDER":      "   ",
		"CORE_SMTP_PORT":          "70000",
		"CORE_SMTP_HOST":          "smtp.example.com", // a host without a sender
	} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			_, err := Load()
			require.ErrorContains(t, err, key)
		})
	}
}

func TestMailConfig_EnabledNeedsHostAndFrom(t *testing.T) {
	require.False(t, MailConfig{Host: "smtp.example.com"}.Enabled())
	require.False(t, MailConfig{From: "a@example.com"}.Enabled())
	require.True(t, MailConfig{Host: "smtp.example.com", From: "a@example.com"}.Enabled())
}
