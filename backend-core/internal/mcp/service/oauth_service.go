package service

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// OAuthClientRepository is the mcp_oauth_clients table as the service needs it.
type OAuthClientRepository interface {
	Get(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error)
	// UpsertMetadata stores what discovery learned. A changed issuer drops the client id and secret reference: they were
	// issued by another authorization server.
	UpsertMetadata(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, meta mcpmodel.OAuthMetadata) (mcpmodel.OAuthClient, error)
	// SetClientID stores a registered id only while none is stored, so two concurrent registrations keep the first.
	SetClientID(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, clientID string) (bool, error)
	// SetCredentials replaces the operator's client id and the reference to its secret.
	SetCredentials(ctx context.Context, db postgres.DBTX, serverID uuid.UUID, clientID string, secretID *uuid.UUID) error
	// Delete removes the row and returns it, so a server's purge can delete the client secret it referenced.
	Delete(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error)
}

// OAuthDiscoveryClient reaches the server and its authorization server; client.OAuthDiscovery implements it.
type OAuthDiscoveryClient interface {
	Discover(ctx context.Context, server mcpmodel.Server) (mcpmodel.OAuthMetadata, error)
	Register(ctx context.Context, meta mcpmodel.OAuthMetadata, redirectURL string) (string, error)
}

// OAuthService owns the OAuth 2.1 side of MCP servers (OD-1): discovery, client registration, the authorization code
// flow with PKCE and the bearer token the registry sends. A token near its expiry is refreshed.
type OAuthService interface {
	// Discover stores the authorization server metadata of server and, when no client id is stored and the server offers
	// dynamic registration, registers core. It runs outside any transaction while it talks to the network.
	Discover(ctx context.Context, server mcpmodel.Server) error
	// SetClient stores the client id (and write-only secret) an operator entered for a server without dynamic
	// registration. The server must have been discovered first.
	SetClient(ctx context.Context, serverID uuid.UUID, patch mcpmodel.OAuthClientPatch) error
	// Start opens an authorization for the signed-in user and returns the URL their browser visits: PKCE S256, the RFC
	// 8707 resource, a single-use state bound to tenant, server and user.
	Start(ctx context.Context, serverID uuid.UUID) (string, error)
	// Callback completes an authorization from the browser's return. It takes the tenant from the stored state, never
	// from the request, and returns the server's id once the state proved valid (uuid.Nil before that).
	Callback(ctx context.Context, cb mcpmodel.OAuthCallback) (uuid.UUID, error)
	// AccessToken is the server's current bearer token, decrypted on every call. A token inside the refresh skew of its
	// expiry is refreshed first, under a per-server lock; a refused refresh marks the server auth_required.
	AccessToken(ctx context.Context, server mcpmodel.Server) (string, error)
	// RenewAccessToken refreshes the token now, because the server answered 401 to it before its expiry. A refused
	// grant is MCP_AUTH_REQUIRED and marks the server auth_required.
	RenewAccessToken(ctx context.Context, server mcpmodel.Server) error
	// Purge deletes every OAuth row and vault secret of a server inside the caller's transaction.
	Purge(ctx context.Context, tx pgx.Tx, serverID uuid.UUID) error
}

type OAuthServiceImpl struct {
	servers     ServerRepository
	clients     OAuthClientRepository
	discovery   OAuthDiscoveryClient
	secrets     SecretStore
	tx          TxRunner
	audit       AuditWriter
	redirectURL string
	flow        OAuthFlow
	flowReady   bool
}

// NewOAuthService takes CORE_MCP_OAUTH_REDIRECT_URL, the redirect URI dynamic registration announces.
func NewOAuthService(servers ServerRepository, clients OAuthClientRepository, discovery OAuthDiscoveryClient, secrets SecretStore,
	tx TxRunner, auditWriter AuditWriter, redirectURL string, opts ...OAuthOption) OAuthService {
	s := &OAuthServiceImpl{servers: servers, clients: clients, discovery: discovery, secrets: secrets, tx: tx, audit: auditWriter, redirectURL: redirectURL}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *OAuthServiceImpl) Discover(ctx context.Context, server mcpmodel.Server) error {
	meta, err := s.discovery.Discover(ctx, server)
	if err != nil {
		return err
	}
	var stored mcpmodel.OAuthClient
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		stored, err = s.store(ctx, tx, server.ID, meta)
		return err
	})
	if err != nil || !stored.NeedsClient() || meta.RegistrationEndpoint == "" {
		return err
	}
	return s.register(ctx, server, stored)
}

// store writes the metadata under the server's lock and drops the secret of a registration the new issuer invalidates.
func (s *OAuthServiceImpl) store(ctx context.Context, tx pgx.Tx, id uuid.UUID, meta mcpmodel.OAuthMetadata) (mcpmodel.OAuthClient, error) {
	if _, err := s.servers.GetForUpdate(ctx, tx, id); err != nil {
		return mcpmodel.OAuthClient{}, err
	}
	previous, found, err := s.clients.Get(ctx, tx, id)
	if err != nil {
		return mcpmodel.OAuthClient{}, err
	}
	stored, err := s.clients.UpsertMetadata(ctx, tx, id, meta)
	if err != nil {
		return mcpmodel.OAuthClient{}, err
	}
	if found && previous.ClientSecretID != nil && stored.ClientSecretID == nil {
		// The row stopped referencing the secret in the upsert, so the foreign key lets the vault delete it.
		if err := s.secrets.Delete(ctx, tx, *previous.ClientSecretID); err != nil {
			return mcpmodel.OAuthClient{}, err
		}
	}
	return stored, nil
}

func (s *OAuthServiceImpl) register(ctx context.Context, server mcpmodel.Server, stored mcpmodel.OAuthClient) error {
	if s.redirectURL == "" {
		return errors.ErrMCPOAuthFailed.WithMessage(messageRedirectURLUnset)
	}
	clientID, err := s.discovery.Register(ctx, stored.OAuthMetadata, s.redirectURL)
	if err != nil {
		return err
	}
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		saved, err := s.clients.SetClientID(ctx, tx, server.ID, clientID)
		if err != nil || !saved {
			return err // not saved: a concurrent registration won, its client id stands
		}
		return s.record(ctx, tx, auditActionOAuthRegistered, server, nil)
	})
}

func (s *OAuthServiceImpl) SetClient(ctx context.Context, serverID uuid.UUID, patch mcpmodel.OAuthClientPatch) error {
	if err := validateClientPatch(patch); err != nil {
		return err
	}
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, err := s.servers.GetForUpdate(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if server.AuthKind != mcpmodel.AuthOAuth {
			return errors.FieldError(mcpmodel.FieldAuthKind, errors.FieldCodeInvalid)
		}
		current, found, err := s.clients.Get(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrConflict.WithMessage(messageDiscoveryRequired)
		}
		return s.applyClient(ctx, tx, server, current, patch)
	})
}

func (s *OAuthServiceImpl) applyClient(ctx context.Context, tx pgx.Tx, server mcpmodel.Server, current mcpmodel.OAuthClient, patch mcpmodel.OAuthClientPatch) error {
	clientID, secretID, err := s.nextCredentials(ctx, tx, current, patch)
	if err != nil {
		return err
	}
	if err := s.clients.SetCredentials(ctx, tx, server.ID, clientID, secretID); err != nil {
		return err
	}
	if current.ClientSecretID != nil && (secretID == nil || *secretID != *current.ClientSecretID) {
		if err := s.secrets.Delete(ctx, tx, *current.ClientSecretID); err != nil {
			return err
		}
	}
	// New credentials invalidate the last probe like any credential change.
	server.Status, server.LastErrorCode = mcpmodel.StatusUnknown, ""
	if err := s.servers.Update(ctx, tx, server); err != nil {
		return err
	}
	return s.record(ctx, tx, auditActionOAuthClientSet, server, map[string]any{metaSecretSet: patch.ClientSecret != nil})
}

// nextCredentials is the client id and secret reference after the patch; a new secret is written to the vault here.
func (s *OAuthServiceImpl) nextCredentials(ctx context.Context, tx pgx.Tx, current mcpmodel.OAuthClient, patch mcpmodel.OAuthClientPatch) (string, *uuid.UUID, error) {
	clientID, secretID := current.ClientID, current.ClientSecretID
	if patch.ClientID != nil && *patch.ClientID != current.ClientID {
		// A secret was issued for one client id: with another id it would be sent to the wrong client.
		clientID, secretID = *patch.ClientID, nil
	}
	if patch.ClientSecret != nil {
		created, err := s.secrets.Put(ctx, tx, *patch.ClientSecret)
		if err != nil {
			return "", nil, err
		}
		secretID = &created
	}
	if clientID == "" {
		return "", nil, errors.FieldError(mcpmodel.FieldOAuthClientID, errors.FieldCodeRequired)
	}
	return clientID, secretID, nil
}

// validateClientPatch applies the same value rules as the header secret: the client id travels in URLs and form bodies,
// the secret in a Basic header, so control bytes are refused for both.
func validateClientPatch(patch mcpmodel.OAuthClientPatch) error {
	if patch.Empty() {
		return errors.ErrValidationFailed.WithMessage(messageNoFieldsToUpdate)
	}
	if patch.ClientID != nil {
		id := *patch.ClientID
		if strings.TrimSpace(id) == "" || len(id) > mcpmodel.OAuthClientIDMaxBytes || hasControlByte(id) {
			return errors.FieldError(mcpmodel.FieldOAuthClientID, errors.FieldCodeInvalid)
		}
	}
	if patch.ClientSecret != nil {
		if err := mcpmodel.ValidateSecretValue(*patch.ClientSecret); err != nil {
			return errors.FieldError(mcpmodel.FieldOAuthClientSecret, errors.FieldCodeInvalid)
		}
	}
	return nil
}

func hasControlByte(value string) bool {
	for i := 0; i < len(value); i++ {
		if c := value[i]; c < ' ' || c == 0x7f {
			return true
		}
	}
	return false
}

func (s *OAuthServiceImpl) record(ctx context.Context, tx pgx.Tx, action string, server mcpmodel.Server, extra map[string]any) error {
	metadata := map[string]any{metaServerID: server.ID.String(), metaSlug: server.Slug}
	for key, value := range extra {
		metadata[key] = value
	}
	return s.audit.Record(ctx, tx, audit.Event{Actor: authmiddleware.AuditActorFromContext(ctx), Action: action, TargetType: auditTargetServer, TargetID: server.ID.String(), Metadata: metadata})
}
