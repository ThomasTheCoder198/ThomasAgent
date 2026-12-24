package config

import (
	"errors"
	"net/url"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

// MembersConfig bounds org member invitations (spec 2026-12-05 §7.3).
type MembersConfig struct {
	// InviteTTL is how long an invitation stays valid; after it the sign-in no longer activates the member and the
	// admin resends the invite.
	InviteTTL time.Duration `env:"INVITE_TTL"`
}

func (c MembersConfig) validate() []error {
	if c.InviteTTL <= 0 {
		return []error{errors.New("CORE_MEMBERS_INVITE_TTL must be > 0")}
	}
	return nil
}

// validatePublicWebURL checks the web origin that invitation emails link to.
func validatePublicWebURL(raw string) []error {
	if parsed, err := url.Parse(raw); err != nil || !parsed.IsAbs() || parsed.Host == "" || !outbound.IsSupportedScheme(parsed.Scheme) {
		return []error{errors.New("CORE_PUBLIC_WEB_URL must be an absolute http(s) URL")}
	}
	return nil
}
