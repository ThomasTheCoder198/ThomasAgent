package model

import (
	"time"

	"github.com/google/uuid"
)

// OAuthMetadata is what discovery learned about a server's authorization server (RFC 9728 + RFC 8414). Resource is the
// MCP server URL the tokens are bound to (RFC 8707).
type OAuthMetadata struct {
	Issuer                string
	AuthorizationEndpoint string
	TokenEndpoint         string
	// RegistrationEndpoint is empty when the server offers no dynamic client registration.
	RegistrationEndpoint string
	Scopes               []string
	Resource             string
}

// OAuthClient is the stored metadata of one server plus the client credentials core uses with it. ClientID is empty
// until registration or the operator provides one; the secret stays in the vault.
type OAuthClient struct {
	ServerID       uuid.UUID
	ClientID       string
	ClientSecretID *uuid.UUID
	OAuthMetadata
	CreatedAt time.Time
	UpdatedAt time.Time
}

// NeedsClient reports a server whose authorization server cannot register core: the operator must enter a client id.
func (c OAuthClient) NeedsClient() bool { return c.ClientID == "" }

// OAuthClientPatch carries the write-only PATCH fields; nil means unchanged.
type OAuthClientPatch struct {
	ClientID     *string
	ClientSecret *string
}

// Empty reports a patch that touches no OAuth field.
func (p OAuthClientPatch) Empty() bool { return p.ClientID == nil && p.ClientSecret == nil }

// Field names of the OAuth client PATCH fields in validation errors.
const (
	FieldOAuthClientID     = "oauthClientId"
	FieldOAuthClientSecret = "oauthClientSecret"

	// OAuthClientIDMaxBytes bounds an operator-entered client id.
	OAuthClientIDMaxBytes = 512
)

// OAuthState is one pending authorization (R19). The callback finds the tenant, server and user here and never takes
// them from the request; the PKCE verifier waits in the vault under VerifierSecretID.
type OAuthState struct {
	State            string
	TenantID         string
	ServerID         uuid.UUID
	UserID           uuid.UUID
	VerifierSecretID uuid.UUID
	ExpiresAt        time.Time
}

// OAuthToken is the stored token reference of a connected server: both tokens stay in the vault.
type OAuthToken struct {
	ServerID        uuid.UUID
	AccessSecretID  uuid.UUID
	RefreshSecretID *uuid.UUID
	// ExpiresAt is nil when the authorization server named no lifetime.
	ExpiresAt *time.Time
	Scope     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// OAuthTokenSet is what a token endpoint answered, before the tokens are vaulted.
type OAuthTokenSet struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    *time.Time
	Scope        string
}

// AuthorizationRequest is what the authorization URL carries: PKCE S256 from Verifier, the RFC 8707 Resource and the
// scopes the server supports.
type AuthorizationRequest struct {
	AuthorizationEndpoint string
	ClientID              string
	RedirectURL           string
	State                 string
	Verifier              string
	Scopes                []string
	Resource              string
}

// TokenExchange trades an authorization code for tokens. ClientSecret is empty for a public client.
type TokenExchange struct {
	TokenEndpoint string
	ClientID      string
	ClientSecret  string
	RedirectURL   string
	Code          string
	Verifier      string
	Resource      string
}

// TokenRefresh trades a refresh token for a new access token. ClientSecret is empty for a public client.
type TokenRefresh struct {
	TokenEndpoint string
	ClientID      string
	ClientSecret  string
	RefreshToken  string
}

// Expired reports a token whose lifetime has passed at now; a token with no named lifetime never expires.
func (t OAuthToken) Expired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// skewLifetimeShare is the largest part of a token's lifetime the refresh skew may cover (1/2): a token that lives no
// longer than the skew would otherwise be refreshed on every request.
const skewLifetimeShare = 2

// NeedsRefresh reports a token that is inside the skew window before its expiry (or past it). The window is capped at
// half the lifetime the row records (issued at UpdatedAt), so a short-lived token is refreshed once, in its second half.
func (t OAuthToken) NeedsRefresh(now time.Time, skew time.Duration) bool {
	if t.ExpiresAt == nil {
		return false
	}
	if lifetime := t.ExpiresAt.Sub(t.UpdatedAt); lifetime > 0 && skew > lifetime/skewLifetimeShare {
		skew = lifetime / skewLifetimeShare
	}
	return !now.Before(t.ExpiresAt.Add(-skew))
}

// OAuthCallback is what the authorization server sent back: a code, or the error it refused with.
type OAuthCallback struct {
	State         string
	Code          string
	ProviderError string
}
