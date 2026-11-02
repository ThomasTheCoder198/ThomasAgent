package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// stateBytes is the entropy of the OAuth state: 32 random bytes make it unguessable (R19).
const stateBytes = 32

// OAuthStateRepository is the mcp_oauth_states table as the flow needs it.
type OAuthStateRepository interface {
	Insert(ctx context.Context, db postgres.DBTX, state mcpmodel.OAuthState) error
	// Consume deletes and returns the state when it belongs to userID; it is the only method that does not scope by the
	// tenant in ctx, because the callback learns the tenant from the state.
	Consume(ctx context.Context, db postgres.DBTX, state string, userID uuid.UUID) (mcpmodel.OAuthState, bool, error)
	DeleteExpired(ctx context.Context, db postgres.DBTX, now time.Time) ([]uuid.UUID, error)
	DeleteForServer(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) ([]uuid.UUID, error)
}

// OAuthTokenRepository is the mcp_oauth_tokens table as the flow needs it.
type OAuthTokenRepository interface {
	Get(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthToken, bool, error)
	Upsert(ctx context.Context, db postgres.DBTX, serverID, accessSecretID uuid.UUID, refreshSecretID *uuid.UUID, expiresAt *time.Time, scope string) error
	Delete(ctx context.Context, db postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthToken, bool, error)
}

// OAuthTokenClient builds the authorization URL and trades a code for tokens; client.OAuthTokenClient implements it.
type OAuthTokenClient interface {
	AuthorizationURL(req mcpmodel.AuthorizationRequest) string
	Exchange(ctx context.Context, req mcpmodel.TokenExchange) (mcpmodel.OAuthTokenSet, error)
}

// OAuthFlow is what the authorization flow needs beyond discovery: its storage, the token endpoint client, how long a
// pending authorization lives (CORE_MCP_OAUTH_STATE_TTL) and the clock.
type OAuthFlow struct {
	States    OAuthStateRepository
	Tokens    OAuthTokenRepository
	Exchanger OAuthTokenClient
	StateTTL  time.Duration
	Now       func() time.Time
}

// OAuthOption adds an optional part to the OAuth service.
type OAuthOption func(*OAuthServiceImpl)

// WithAuthorizationFlow enables Start, Callback and AccessToken; without it they answer MCP_OAUTH_FAILED.
func WithAuthorizationFlow(flow OAuthFlow) OAuthOption {
	return func(s *OAuthServiceImpl) { s.flow = flow; s.flowReady = true }
}

func (s *OAuthServiceImpl) Start(ctx context.Context, serverID uuid.UUID) (string, error) {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok {
		return "", errors.ErrUnauthenticated
	}
	if !s.flowReady || s.redirectURL == "" {
		return "", errors.ErrMCPOAuthFailed.WithMessage("CORE_MCP_OAUTH_REDIRECT_URL is not configured")
	}
	verifier, state, err := newAuthorizationSecrets()
	if err != nil {
		return "", err
	}
	var request mcpmodel.AuthorizationRequest
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, client, err := s.connectable(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if err := s.purgeExpiredStates(ctx, tx); err != nil {
			return err
		}
		verifierID, err := s.secrets.Put(ctx, tx, verifier)
		if err != nil {
			return err
		}
		if err := s.flow.States.Insert(ctx, tx, mcpmodel.OAuthState{State: state, ServerID: server.ID, UserID: user.ID,
			VerifierSecretID: verifierID, ExpiresAt: s.flow.Now().Add(s.flow.StateTTL)}); err != nil {
			return err
		}
		request = mcpmodel.AuthorizationRequest{AuthorizationEndpoint: client.AuthorizationEndpoint, ClientID: client.ClientID,
			RedirectURL: s.redirectURL, State: state, Verifier: verifier, Scopes: client.Scopes, Resource: server.URL}
		return nil
	})
	if err != nil {
		return "", err
	}
	return s.flow.Exchanger.AuthorizationURL(request), nil
}

// connectable loads the OAuth server and its discovered client; both must exist and the client must have an id.
func (s *OAuthServiceImpl) connectable(ctx context.Context, tx pgx.Tx, serverID uuid.UUID) (mcpmodel.Server, mcpmodel.OAuthClient, error) {
	server, err := s.servers.GetForUpdate(ctx, tx, serverID)
	if err != nil {
		return mcpmodel.Server{}, mcpmodel.OAuthClient{}, err
	}
	if server.AuthKind != mcpmodel.AuthOAuth {
		return mcpmodel.Server{}, mcpmodel.OAuthClient{}, errors.FieldError(mcpmodel.FieldAuthKind, errors.FieldCodeInvalid)
	}
	client, found, err := s.clients.Get(ctx, tx, serverID)
	if err != nil {
		return mcpmodel.Server{}, mcpmodel.OAuthClient{}, err
	}
	if !found {
		return mcpmodel.Server{}, mcpmodel.OAuthClient{}, errors.ErrConflict.WithMessage("test the server first so its OAuth metadata is discovered")
	}
	if client.NeedsClient() {
		return mcpmodel.Server{}, mcpmodel.OAuthClient{}, errors.ErrConflict.WithMessage("enter an OAuth client id: the authorization server offers no dynamic registration")
	}
	return server, client, nil
}

// purgeExpiredStates drops the org's abandoned authorizations (and their verifiers) so they do not pile up.
func (s *OAuthServiceImpl) purgeExpiredStates(ctx context.Context, tx pgx.Tx) error {
	ids, err := s.flow.States.DeleteExpired(ctx, tx, s.flow.Now())
	if err != nil {
		return err
	}
	return s.deleteSecrets(ctx, tx, ids...)
}

// deleteSecrets removes vault rows; one that is already gone is not an error.
func (s *OAuthServiceImpl) deleteSecrets(ctx context.Context, tx pgx.Tx, ids ...uuid.UUID) error {
	for _, id := range ids {
		if err := s.secrets.Delete(ctx, tx, id); err != nil && !stderrors.Is(err, errors.ErrVaultSecretNotFound) {
			return err
		}
	}
	return nil
}

func newAuthorizationSecrets() (verifier, state string, err error) {
	raw := make([]byte, stateBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("oauth state: %w", err)
	}
	return oauth2.GenerateVerifier(), base64.RawURLEncoding.EncodeToString(raw), nil
}

// pending is a consumed state with its verifier, under the tenant of the state.
type pending struct {
	ctx      context.Context
	state    mcpmodel.OAuthState
	verifier string
}

// Callback completes an authorization. It returns the server's id once the state proved valid, so the caller can send
// the browser back to that server's page even when the exchange then fails; an invalid state names no server (uuid.Nil).
func (s *OAuthServiceImpl) Callback(ctx context.Context, cb mcpmodel.OAuthCallback) (uuid.UUID, error) {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok {
		return uuid.Nil, errors.ErrUnauthenticated
	}
	if !s.flowReady || cb.State == "" {
		return uuid.Nil, errors.ErrMCPOAuthFailed
	}
	p, err := s.takePending(ctx, cb.State, user.ID)
	if err != nil {
		return uuid.Nil, err
	}
	serverID := p.state.ServerID
	if cb.ProviderError != "" || cb.Code == "" {
		return serverID, errors.ErrMCPOAuthFailed
	}
	exchange, err := s.exchangeFor(p, cb.Code)
	if err != nil {
		return serverID, err
	}
	set, err := s.flow.Exchanger.Exchange(p.ctx, exchange)
	if err != nil {
		return serverID, err
	}
	return serverID, s.storeTokens(p.ctx, serverID, set)
}

// takePending consumes the state (single use, same user only) and moves to the state's tenant: from here on every read
// and write is scoped to the org that started the authorization, never to anything the request sent.
func (s *OAuthServiceImpl) takePending(ctx context.Context, state string, userID uuid.UUID) (pending, error) {
	var p pending
	expired := false
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		consumed, found, err := s.flow.States.Consume(ctx, tx, state, userID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrMCPOAuthFailed
		}
		scoped := tenant.WithID(ctx, consumed.TenantID)
		if !consumed.ExpiresAt.After(s.flow.Now()) {
			// An expired state is consumed too, so it cannot be tried again, and its verifier leaves the vault.
			// The transaction must commit the deletion, so the refusal is reported after it, not by returning it here.
			expired = true
			return s.deleteSecrets(scoped, tx, consumed.VerifierSecretID)
		}
		verifier, err := s.secrets.Get(scoped, tx, consumed.VerifierSecretID)
		if err != nil {
			return err
		}
		if err := s.deleteSecrets(scoped, tx, consumed.VerifierSecretID); err != nil {
			return err
		}
		p = pending{ctx: scoped, state: consumed, verifier: verifier}
		return nil
	})
	if err != nil {
		if stderrors.Is(err, errors.ErrVaultSecretNotFound) || stderrors.Is(err, errors.ErrVaultDecrypt) {
			return pending{}, errors.ErrMCPOAuthFailed
		}
		return pending{}, err
	}
	if expired {
		return pending{}, errors.ErrMCPOAuthFailed
	}
	return p, nil
}

// exchangeFor reads the server's client (and secret) fresh, outside the network call that follows.
func (s *OAuthServiceImpl) exchangeFor(p pending, code string) (mcpmodel.TokenExchange, error) {
	var exchange mcpmodel.TokenExchange
	err := s.tx.WithTransaction(p.ctx, func(tx pgx.Tx) error {
		server, client, err := s.connectable(p.ctx, tx, p.state.ServerID)
		if err != nil {
			return err
		}
		exchange = mcpmodel.TokenExchange{TokenEndpoint: client.TokenEndpoint, ClientID: client.ClientID, RedirectURL: s.redirectURL,
			Code: code, Verifier: p.verifier, Resource: server.URL}
		if client.ClientSecretID != nil {
			exchange.ClientSecret, err = s.secrets.Get(p.ctx, tx, *client.ClientSecretID)
		}
		return err
	})
	return exchange, err
}

// storeTokens vaults the tokens, points the server at them, drops the previous ones and resets the status so the next
// test or sync decides the health. Audit rows carry no token.
func (s *OAuthServiceImpl) storeTokens(ctx context.Context, serverID uuid.UUID, set mcpmodel.OAuthTokenSet) error {
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, err := s.servers.GetForUpdate(ctx, tx, serverID)
		if err != nil {
			return err
		}
		previous, hadPrevious, err := s.flow.Tokens.Get(ctx, tx, serverID)
		if err != nil {
			return err
		}
		accessID, err := s.secrets.Put(ctx, tx, set.AccessToken)
		if err != nil {
			return err
		}
		var refreshID *uuid.UUID
		if set.RefreshToken != "" {
			id, err := s.secrets.Put(ctx, tx, set.RefreshToken)
			if err != nil {
				return err
			}
			refreshID = &id
		}
		if err := s.flow.Tokens.Upsert(ctx, tx, serverID, accessID, refreshID, set.ExpiresAt, set.Scope); err != nil {
			return err
		}
		if hadPrevious {
			if err := s.deleteSecrets(ctx, tx, previousSecrets(previous)...); err != nil {
				return err
			}
		}
		server.Status, server.LastErrorCode = mcpmodel.StatusUnknown, ""
		if err := s.servers.Update(ctx, tx, server); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionOAuthConnected, server, nil)
	})
}

func previousSecrets(token mcpmodel.OAuthToken) []uuid.UUID {
	ids := []uuid.UUID{token.AccessSecretID}
	if token.RefreshSecretID != nil {
		ids = append(ids, *token.RefreshSecretID)
	}
	return ids
}

// AccessToken decrypts the stored access token on every call and never caches it. A server that was never connected,
// or whose token left the vault, needs authorization.
func (s *OAuthServiceImpl) AccessToken(ctx context.Context, server mcpmodel.Server) (string, error) {
	if !s.flowReady {
		return "", errors.ErrMCPAuthRequired
	}
	var value string
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		token, found, err := s.flow.Tokens.Get(ctx, tx, server.ID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrMCPAuthRequired
		}
		value, err = s.secrets.Get(ctx, tx, token.AccessSecretID)
		return err
	})
	if stderrors.Is(err, errors.ErrVaultSecretNotFound) {
		return "", errors.ErrMCPAuthRequired
	}
	return value, err
}

// Purge removes every OAuth row of a deleted server and the vault secrets they referenced: rows first, because the
// foreign keys point at the secrets.
func (s *OAuthServiceImpl) Purge(ctx context.Context, tx pgx.Tx, serverID uuid.UUID) error {
	secretIDs, err := s.purgeFlowRows(ctx, tx, serverID)
	if err != nil {
		return err
	}
	client, found, err := s.clients.Delete(ctx, tx, serverID)
	if err != nil {
		return err
	}
	if found && client.ClientSecretID != nil {
		secretIDs = append(secretIDs, *client.ClientSecretID)
	}
	return s.deleteSecrets(ctx, tx, secretIDs...)
}

// purgeFlowRows deletes the pending states and the token row and returns the secrets they referenced.
func (s *OAuthServiceImpl) purgeFlowRows(ctx context.Context, tx pgx.Tx, serverID uuid.UUID) ([]uuid.UUID, error) {
	if !s.flowReady {
		return nil, nil
	}
	secretIDs, err := s.flow.States.DeleteForServer(ctx, tx, serverID)
	if err != nil {
		return nil, err
	}
	token, found, err := s.flow.Tokens.Delete(ctx, tx, serverID)
	if err != nil {
		return nil, err
	}
	if found {
		secretIDs = append(secretIDs, previousSecrets(token)...)
	}
	return secretIDs, nil
}
