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
