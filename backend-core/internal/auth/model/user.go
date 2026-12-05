package model

import (
	"strings"

	"github.com/google/uuid"
)

// Kind separates the platform admin (password login) from members (Google login, per-org permissions).
type Kind string

const (
	KindPlatformAdmin Kind = "platform_admin"
	KindMember        Kind = "member"
)

// User is an account of the platform tenant. GoogleSub is nil until a member signs in with Google.
type User struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	Kind        Kind
	GoogleSub   *string
}

// IsPlatformAdmin reports whether the user may use password login and bypasses permission checks.
func (u User) IsPlatformAdmin() bool { return u.Kind == KindPlatformAdmin }

// NormalizeEmail makes lookups and limiter identities ignore case and surrounding spaces.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
