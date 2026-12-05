package model

import (
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// Stored statuses of org_members.status.
const (
	StatusInvited = "invited"
	StatusActive  = "active"
	// StatusExpired is never stored: EffectiveStatus derives it from an invitation whose expiry has passed.
	StatusExpired = "expired"
)

// Stored values of org_members.email_status.
const (
	EmailPending       = "pending"
	EmailSent          = "sent"
	EmailFailed        = "failed"
	EmailNotConfigured = "not_configured"
)

// StreamInviteEmail is the outbox topic and Redis Stream of the invitation email job (spec §7.3, plan D8).
const StreamInviteEmail = "members.invite-email"

// Locales of the invitation email, the UI languages of the inviter.
const (
	LocaleVI = "vi"
	LocaleEN = "en"
)

// InviteEmailPayload is the whole job payload: no address and no org name, the handler reads the row (plan D8).
type InviteEmailPayload struct {
	MemberID string `json:"memberId"`
	Locale   string `json:"locale"`
}

// Member is one person's access to one org. UserID stays nil until the invitation is accepted by a Google sign-in.
type Member struct {
	ID              uuid.UUID
	OrgID           string
	Email           string
	UserID          *uuid.UUID
	DisplayName     string
	Permissions     permission.Set
	Status          string
	InvitedBy       uuid.UUID
	InvitedAt       time.Time
	InviteExpiresAt time.Time
	JoinedAt        *time.Time
	EmailStatus     string
	EmailSentAt     *time.Time
}

// EffectiveStatus is "active", "invited", or "expired" for an invitation that outlived its expiry.
func (m Member) EffectiveStatus(now time.Time) string {
	if m.Status == StatusActive {
		return StatusActive
	}
	if !m.InviteExpiresAt.After(now) {
		return StatusExpired
	}
	return StatusInvited
}

// NormalizeLocale keeps the two supported languages and falls back to Vietnamese, the product default.
func NormalizeLocale(locale string) string {
	if locale == LocaleEN {
		return LocaleEN
	}
	return LocaleVI
}
