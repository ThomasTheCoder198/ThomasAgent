// Package service holds the Google domain's rules: the org's connection (OAuth, refresh, revoke), the KB sources and their
// periodic sync.
package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	stderrors "errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googleclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/client"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	googlerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	// stateBytes is the entropy of the OAuth state: 32 random bytes make it unguessable.
	stateBytes = 32

	// refreshLockPrefix names the per-org refresh lock; one refresh at a time keeps a rotating token from being spent twice.
	refreshLockPrefix = "lock:google-oauth:"
	// refreshLockPoll is how often a run that lost the lock looks for the winner's token: a fixed pacing, not a tunable.
	refreshLockPoll = 100 * time.Millisecond
	// refreshLockBudgets is how many HTTP budgets (CORE_GOOGLE_HTTP_TIMEOUT) the refresh lock lives: one token call plus
	// two short transactions fit in a few.
	refreshLockBudgets = 2

	auditActorUserPrefix    = "user:"
	auditActorSystem        = "system"
	auditTargetGoogle       = "google_connection"
	auditActionConnected    = "google.connected"
	auditActionDisconnected = "google.disconnected"
	auditActionRevoked      = "google.revoked"
	metaEmail               = "email"

	reasonField         = "reason"
	reasonNotConfigured = "google_not_configured"
	reasonPickerOff     = "google_picker_not_configured"

	logRefreshed         = "google token refreshed"
	logRefreshFailed     = "google token refresh failed"
	logRevokeFailed      = "google token revoke failed; the secrets were deleted anyway"
	logStatusWriteFailed = "google connection status write failed"
)

// GoogleAuthService is the org's Google connection: connect with OAuth (PKCE), hand out a fresh access token, disconnect.
type GoogleAuthService interface {
	// Start opens an authorization and returns the URL to send the operator to.
	Start(ctx context.Context) (string, error)
	// Callback completes an authorization for the user that started it. The tenant comes from the stored state.
	Callback(ctx context.Context, cb googlemodel.OAuthCallback) error
	Connection(ctx context.Context) (googlemodel.ConnectionView, error)
	// Disconnect revokes the tokens at Google, deletes them and flags the org's KB sources. Disconnecting an org that
	// never connected succeeds.
	Disconnect(ctx context.Context) error
	// AccessToken returns the org's access token, refreshed first when it is close to its expiry. A refused grant marks
	// the connection revoked and answers GOOGLE_AUTH_REQUIRED; an org without a connection answers GOOGLE_NOT_CONNECTED.
	AccessToken(ctx context.Context) (string, error)
	// RevokeAuthorization records a confirmed loss of Google access (Drive refused the token): the connection becomes
	// revoked and the org's sources auth_required. It always answers GOOGLE_AUTH_REQUIRED.
	RevokeAuthorization(ctx context.Context) error
	PickerConfig(ctx context.Context) (googlemodel.PickerConfig, error)
}

// OAuthClient is the part of client.OAuthClient the service uses.
type OAuthClient interface {
	AuthorizationURL(state, verifier string) string
	Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error)
	Refresh(ctx context.Context, refreshToken string) (*oauth2.Token, error)
	Email(ctx context.Context, accessToken string) (string, error)
	Revoke(ctx context.Context, token string) error
}

var _ OAuthClient = (*googleclient.OAuthClient)(nil)

// SecretStore is the vault as the service needs it; vault.Store implements it.
type SecretStore interface {
	Put(ctx context.Context, db postgres.DBTX, plaintext string) (uuid.UUID, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (string, error)
	Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
}

// TxRunner runs fn in one transaction; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// SourceFlagger flips the org's KB sources when Google access is lost or restored; repository.SourceRepo implements it.
type SourceFlagger interface {
	MarkAuthRequired(ctx context.Context, db postgres.DBTX) (int64, error)
	ResetAuthRequired(ctx context.Context, db postgres.DBTX) (int64, error)
}

// RefreshLocker is a lock that spans core processes, so a serve and a worker never refresh one org at once.
type RefreshLocker interface {
	Lock(ctx context.Context, key string, ttl time.Duration) (release func(), acquired bool, err error)
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

type AuthDeps struct {
	Tx          TxRunner
	Connections googlerepository.ConnectionRepo
	States      googlerepository.OAuthStateRepo
	Sources     SourceFlagger
	Secrets     SecretStore
	OAuth       OAuthClient
	// Locker is optional: without it two processes may refresh at once.
	Locker RefreshLocker
	Audit  AuditWriter
	Config config.GoogleConfig
	Log    *slog.Logger
	Now    func() time.Time
}

type GoogleAuthServiceImpl struct{ deps AuthDeps }

func NewGoogleAuthService(deps AuthDeps) GoogleAuthService {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &GoogleAuthServiceImpl{deps: deps}
}

// notConfigured is the answer of every route that needs the owner's OAuth client when there is none.
func notConfigured(reason string) error {
	return errors.ErrGoogleNotConnected.WithDetails(map[string]any{reasonField: reason})
}

func (s *GoogleAuthServiceImpl) Start(ctx context.Context) (string, error) {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok {
		return "", errors.ErrUnauthenticated
	}
	if !s.deps.Config.Configured() {
		return "", notConfigured(reasonNotConfigured)
	}
	verifier, state, err := newAuthorizationSecrets()
	if err != nil {
		return "", err
	}
	err = s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		expired, err := s.deps.States.DeleteExpired(ctx, tx, s.deps.Now())
		if err != nil {
			return err
		}
		if err := s.deleteSecrets(ctx, tx, expired...); err != nil {
			return err
		}
		verifierID, err := s.deps.Secrets.Put(ctx, tx, verifier)
		if err != nil {
			return err
		}
		return s.deps.States.Insert(ctx, tx, googlemodel.OAuthState{State: state, UserID: user.ID, VerifierSecretID: verifierID,
			ExpiresAt: s.deps.Now().Add(s.deps.Config.OAuthStateTTL)})
	})
	if err != nil {
		return "", err
	}
	return s.deps.OAuth.AuthorizationURL(state, verifier), nil
}

func newAuthorizationSecrets() (verifier, state string, err error) {
	raw := make([]byte, stateBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("oauth state: %w", err)
	}
	return oauth2.GenerateVerifier(), base64.RawURLEncoding.EncodeToString(raw), nil
}

// deleteSecrets removes vault rows; one that is already gone is not an error.
func (s *GoogleAuthServiceImpl) deleteSecrets(ctx context.Context, tx pgx.Tx, ids ...uuid.UUID) error {
	for _, id := range ids {
		if err := s.deps.Secrets.Delete(ctx, tx, id); err != nil && !stderrors.Is(err, errors.ErrVaultSecretNotFound) {
			return err
		}
	}
	return nil
}

// pending is a consumed state with its verifier, under the tenant of the state.
type pending struct {
	ctx      context.Context
	verifier string
}

func (s *GoogleAuthServiceImpl) Callback(ctx context.Context, cb googlemodel.OAuthCallback) error {
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok {
		return errors.ErrUnauthenticated
	}
	if !s.deps.Config.Configured() || cb.State == "" {
		return errors.ErrGoogleOAuthFailed
	}
	p, err := s.takePending(ctx, cb.State, user.ID)
	if err != nil {
		return err
	}
	if cb.ProviderError != "" || cb.Code == "" {
		return errors.ErrGoogleOAuthFailed
	}
	token, err := s.deps.OAuth.Exchange(p.ctx, cb.Code, p.verifier)
	if err != nil {
		return err
	}
	// Google issues a refresh token with prompt=consent. Without one the connection would die within the hour, so the
	// authorization counts as failed rather than half-connected.
	if token.RefreshToken == "" {
		return errors.ErrGoogleOAuthFailed
	}
	email, err := s.deps.OAuth.Email(p.ctx, token.AccessToken)
	if err != nil {
		return err
	}
	return s.storeConnection(p.ctx, email, token)
}

// takePending consumes the state (single use, same user only) and moves to the state's tenant: from here on every read
// and write is scoped to the org that started the authorization, never to anything the request sent.
func (s *GoogleAuthServiceImpl) takePending(ctx context.Context, state string, userID uuid.UUID) (pending, error) {
	var p pending
	expired := false
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		consumed, found, err := s.deps.States.Consume(ctx, tx, state, userID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrGoogleOAuthFailed
		}
		scoped := tenant.WithID(ctx, consumed.TenantID)
		if !consumed.ExpiresAt.After(s.deps.Now()) {
			// An expired state is consumed too, so it cannot be tried again, and its verifier leaves the vault. The
			// transaction must commit the deletion, so the refusal is reported after it.
			expired = true
			return s.deleteSecrets(scoped, tx, consumed.VerifierSecretID)
		}
		verifier, err := s.deps.Secrets.Get(scoped, tx, consumed.VerifierSecretID)
		if err != nil {
			return err
		}
		if err := s.deleteSecrets(scoped, tx, consumed.VerifierSecretID); err != nil {
			return err
		}
		p = pending{ctx: scoped, verifier: verifier}
		return nil
	})
	if err != nil {
		if stderrors.Is(err, errors.ErrVaultSecretNotFound) || stderrors.Is(err, errors.ErrVaultDecrypt) {
			return pending{}, errors.ErrGoogleOAuthFailed
		}
		return pending{}, err
	}
	if expired {
		return pending{}, errors.ErrGoogleOAuthFailed
	}
	return p, nil
}

// storeConnection vaults the tokens, points the org's connection at them, drops the ones it replaces and brings the
// org's flagged sources back (the reconnect is what they waited for).
func (s *GoogleAuthServiceImpl) storeConnection(ctx context.Context, email string, token *oauth2.Token) error {
	return s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		accessID, err := s.deps.Secrets.Put(ctx, tx, token.AccessToken)
		if err != nil {
			return err
		}
		refreshID, err := s.deps.Secrets.Put(ctx, tx, token.RefreshToken)
		if err != nil {
			return err
		}
		now := s.deps.Now()
		previous, had, err := s.deps.Connections.Upsert(ctx, tx, googlemodel.Connection{ID: uuid.New(), Email: email, AccessSecretID: accessID,
			RefreshSecretID: &refreshID, ExpiresAt: token.Expiry, Scopes: []string{googleclient.GoogleDriveScope, googleclient.GoogleEmailScope},
			Status: googlemodel.ConnectionConnected, ConnectedAt: now})
		if err != nil {
			return err
		}
		if had {
			if err := s.deleteSecrets(ctx, tx, secretsOf(previous)...); err != nil {
				return err
			}
		}
		if _, err := s.deps.Sources.ResetAuthRequired(ctx, tx); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionConnected, map[string]any{metaEmail: email})
	})
}

func secretsOf(c googlemodel.Connection) []uuid.UUID {
	ids := []uuid.UUID{c.AccessSecretID}
	if c.RefreshSecretID != nil {
		ids = append(ids, *c.RefreshSecretID)
	}
	return ids
}

func (s *GoogleAuthServiceImpl) Connection(ctx context.Context) (googlemodel.ConnectionView, error) {
	view := googlemodel.ConnectionView{Configured: s.deps.Config.Configured(), Status: googlemodel.ConnectionNone}
	var connection googlemodel.Connection
	var found bool
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) (err error) {
		connection, found, err = s.deps.Connections.Get(ctx, tx)
		return err
	})
	if err != nil || !found {
		return view, err
	}
	view.Status, view.Email, view.ConnectedAt = connection.Status, &connection.Email, &connection.ConnectedAt
	return view, nil
}

func (s *GoogleAuthServiceImpl) Disconnect(ctx context.Context) error {
	var revoke string
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) (err error) {
		revoke, err = s.dropConnection(ctx, tx)
		return err
	})
	if err != nil || revoke == "" {
		return err
	}
	// Revoking at Google is the last, best-effort step: the secrets are already gone, so a Google outage must not keep the
	// operator from disconnecting.
	if err := s.deps.OAuth.Revoke(context.WithoutCancel(ctx), revoke); err != nil && s.deps.Log != nil {
		s.deps.Log.WarnContext(ctx, logRevokeFailed, logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
	return nil
}

// dropConnection deletes the connection, its pending authorizations and every secret they held, flags the org's sources,
// and returns the token Google should be told to forget (empty when there was nothing to revoke).
func (s *GoogleAuthServiceImpl) dropConnection(ctx context.Context, tx pgx.Tx) (string, error) {
	connection, found, err := s.deps.Connections.Delete(ctx, tx)
	if err != nil {
		return "", err
	}
	pendingVerifiers, err := s.deps.States.DeleteForTenant(ctx, tx)
	if err != nil {
		return "", err
	}
	if !found {
		return "", s.deleteSecrets(ctx, tx, pendingVerifiers...)
	}
	// The refresh token revokes the whole grant at Google; without one the access token is the best there is.
	revoke, err := s.revocable(ctx, tx, connection)
	if err != nil {
		return "", err
	}
	if err := s.deleteSecrets(ctx, tx, append(secretsOf(connection), pendingVerifiers...)...); err != nil {
		return "", err
	}
	if _, err := s.deps.Sources.MarkAuthRequired(ctx, tx); err != nil {
		return "", err
	}
	return revoke, s.record(ctx, tx, auditActionDisconnected, map[string]any{metaEmail: connection.Email})
}

// revocable reads the token to revoke before its secret is deleted; an unreadable secret just means nothing to revoke.
func (s *GoogleAuthServiceImpl) revocable(ctx context.Context, tx pgx.Tx, connection googlemodel.Connection) (string, error) {
	id := connection.AccessSecretID
	if connection.RefreshSecretID != nil {
		id = *connection.RefreshSecretID
	}
	value, err := s.deps.Secrets.Get(ctx, tx, id)
	switch {
	case stderrors.Is(err, errors.ErrVaultSecretNotFound) || stderrors.Is(err, errors.ErrVaultDecrypt):
		return "", nil
	case err != nil:
		return "", err
	}
	return value, nil
}

func (s *GoogleAuthServiceImpl) PickerConfig(ctx context.Context) (googlemodel.PickerConfig, error) {
	if !s.deps.Config.Configured() {
		return googlemodel.PickerConfig{}, notConfigured(reasonNotConfigured)
	}
	if s.deps.Config.PickerAPIKey == "" || s.deps.Config.AppID == "" {
		return googlemodel.PickerConfig{}, notConfigured(reasonPickerOff)
	}
	token, expiresAt, err := s.accessToken(ctx)
	if err != nil {
		return googlemodel.PickerConfig{}, err
	}
	return googlemodel.PickerConfig{APIKey: s.deps.Config.PickerAPIKey, AppID: s.deps.Config.AppID, ClientID: s.deps.Config.ClientID,
		AccessToken: token, ExpiresAt: expiresAt}, nil
}

func (s *GoogleAuthServiceImpl) record(ctx context.Context, tx pgx.Tx, action string, meta map[string]any) error {
	if s.deps.Audit == nil {
		return nil
	}
	return s.deps.Audit.Record(ctx, tx, audit.Event{Actor: actorOf(ctx), Action: action, TargetType: auditTargetGoogle, Metadata: meta})
}

func actorOf(ctx context.Context) string {
	if user, ok := authmiddleware.UserFromContext(ctx); ok {
		return auditActorUserPrefix + user.ID.String()
	}
	return auditActorSystem
}
