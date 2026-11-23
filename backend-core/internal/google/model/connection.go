// Package model holds the Google domain types: an org's connection, the pending authorization and the Docs/Sheets
// linked into Knowledge Bases.
package model

import (
	"time"

	"github.com/google/uuid"
)

// ConnectionStatus is what the database stores; ConnectionNone exists only in the HTTP answer for an org that never
// connected.
type ConnectionStatus string

const (
	ConnectionConnected ConnectionStatus = "connected"
	ConnectionRevoked   ConnectionStatus = "revoked"
	ConnectionNone      ConnectionStatus = "none"
)

// Connection is the one Google account of an org. The tokens are vault secrets referenced by id.
type Connection struct {
	TenantID        string
	ID              uuid.UUID
	Email           string
	AccessSecretID  uuid.UUID
	RefreshSecretID *uuid.UUID
	ExpiresAt       time.Time
	Scopes          []string
	Status          ConnectionStatus
	ConnectedAt     time.Time
}

// NeedsRefresh reports whether the access token is inside skew of its expiry (or past it).
func (c Connection) NeedsRefresh(now time.Time, skew time.Duration) bool {
	return !now.Add(skew).Before(c.ExpiresAt)
}

// Expired reports whether the access token is already unusable.
func (c Connection) Expired(now time.Time) bool { return !now.Before(c.ExpiresAt) }

// ConnectionView is what the connection route shows.
type ConnectionView struct {
	// Configured is false while the owner has not supplied an OAuth client: the UI explains instead of offering Connect.
	Configured  bool
	Status      ConnectionStatus
	Email       *string
	ConnectedAt *time.Time
}

// OAuthState is one pending authorization. The callback learns tenant and user from it, never from the request.
type OAuthState struct {
	State            string
	TenantID         string
	UserID           uuid.UUID
	VerifierSecretID uuid.UUID
	ExpiresAt        time.Time
}

// TokenSet is what Google returned for a code or a refresh token.
type TokenSet struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// PickerConfig is everything the browser needs to open the Google Picker: public ids and a short-lived access token,
// never a refresh token.
type PickerConfig struct {
	APIKey      string
	AppID       string
	ClientID    string
	AccessToken string
	ExpiresAt   time.Time
}

// OAuthCallback is what Google's redirect carried: the state, and the code or the provider's error.
type OAuthCallback struct {
	State         string
	Code          string
	ProviderError string
}
