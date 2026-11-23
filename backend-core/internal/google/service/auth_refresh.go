package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	googlemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/google/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// AccessToken decrypts the stored access token on every call and never caches it. A token inside the refresh skew of its
// expiry is refreshed first.
func (s *GoogleAuthServiceImpl) AccessToken(ctx context.Context) (string, error) {
	token, _, err := s.accessToken(ctx)
	return token, err
}

func (s *GoogleAuthServiceImpl) accessToken(ctx context.Context) (string, time.Time, error) {
	if !s.deps.Config.Configured() {
		return "", time.Time{}, notConfigured(reasonNotConfigured)
	}
	connection, value, err := s.readToken(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if !connection.NeedsRefresh(s.deps.Now(), s.deps.Config.RefreshSkew) {
		return value, connection.ExpiresAt, nil
	}
	return s.refresh(ctx, connection)
}

// readToken returns the connection row and the decrypted access token. A revoked connection needs the operator to
// reconnect, and an org that never connected has nothing.
func (s *GoogleAuthServiceImpl) readToken(ctx context.Context) (googlemodel.Connection, string, error) {
	var connection googlemodel.Connection
	var value string
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		stored, found, err := s.deps.Connections.Get(ctx, tx)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrGoogleNotConnected
		}
		if stored.Status == googlemodel.ConnectionRevoked {
			return errors.ErrGoogleAuthRequired
		}
		connection = stored
		value, err = s.deps.Secrets.Get(ctx, tx, stored.AccessSecretID)
		return err
	})
	if stderrors.Is(err, errors.ErrVaultSecretNotFound) {
		return googlemodel.Connection{}, "", errors.ErrGoogleAuthRequired
	}
	return connection, value, err
}

// refresh runs one refresh under the org's lock. seen is the connection the caller found stale: when the lock turns out
// to guard a token that is no longer it, another run already refreshed and its result is used instead.
func (s *GoogleAuthServiceImpl) refresh(ctx context.Context, seen googlemodel.Connection) (string, time.Time, error) {
	release, adopted, err := s.acquireRefresh(ctx, seen)
	if err != nil {
		return "", time.Time{}, err
	}
	if adopted != nil {
		return adopted.value, adopted.expiresAt, nil
	}
	defer release()
	// Read again under the lock: a refresh that finished between the caller's read and the lock is already stored.
	connection, value, err := s.readToken(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	if connection.AccessSecretID != seen.AccessSecretID {
		return value, connection.ExpiresAt, nil
	}
	return s.renew(ctx, connection, value)
}

type adoptedToken struct {
	value     string
	expiresAt time.Time
}

// acquireRefresh takes the lock or, while another run holds it, waits for that run's token to appear. Without a Locker it
// returns at once with a no-op release.
func (s *GoogleAuthServiceImpl) acquireRefresh(ctx context.Context, seen googlemodel.Connection) (release func(), adopted *adoptedToken, err error) {
	if s.deps.Locker == nil {
		return func() {}, nil, nil
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, nil, err
	}
	lockTTL := refreshLockBudgets * s.deps.Config.HTTPTimeout
	ctx, cancel := context.WithTimeout(ctx, lockTTL)
	defer cancel()
	for {
		release, acquired, err := s.deps.Locker.Lock(ctx, refreshLockPrefix+tenantID, lockTTL)
		if err != nil {
			return nil, nil, err
		}
		if acquired {
			return release, nil, nil
		}
		connection, current, err := s.readToken(ctx)
		if err != nil {
			return nil, nil, err
		}
		if connection.AccessSecretID != seen.AccessSecretID {
			return nil, &adoptedToken{value: current, expiresAt: connection.ExpiresAt}, nil
		}
		select {
		case <-ctx.Done():
			return nil, nil, errors.ErrDependencyTimeout
		case <-time.After(refreshLockPoll):
		}
	}
}

// renew asks Google for a new token. A refused grant marks the connection revoked and its sources auth_required, and
// deletes nothing (the operator's reconnect replaces the rows). A token endpoint that cannot be reached is not a verdict:
// a token that still has life left keeps working and the next call tries again.
func (s *GoogleAuthServiceImpl) renew(ctx context.Context, connection googlemodel.Connection, value string) (string, time.Time, error) {
	usable := !connection.Expired(s.deps.Now())
	if connection.RefreshSecretID == nil {
		if usable {
			return value, connection.ExpiresAt, nil
		}
		return "", time.Time{}, s.RevokeAuthorization(ctx)
	}
	refreshToken, err := s.readSecret(ctx, *connection.RefreshSecretID)
	switch {
	case stderrors.Is(err, errors.ErrVaultSecretNotFound):
		return "", time.Time{}, s.RevokeAuthorization(ctx)
	case err != nil:
		return "", time.Time{}, err
	}
	start := time.Now()
	set, err := s.deps.OAuth.Refresh(ctx, refreshToken)
	s.logRefresh(ctx, time.Since(start), err)
	switch {
	case stderrors.Is(err, errors.ErrGoogleAuthRequired):
		return "", time.Time{}, s.RevokeAuthorization(ctx)
	case err != nil && usable:
		return value, connection.ExpiresAt, nil
	case err != nil:
		return "", time.Time{}, err
	}
	return s.storeRefreshed(ctx, connection, set)
}

func (s *GoogleAuthServiceImpl) readSecret(ctx context.Context, id uuid.UUID) (string, error) {
	var value string
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) (err error) {
		value, err = s.deps.Secrets.Get(ctx, tx, id)
		return err
	})
	return value, err
}

// storeRefreshed vaults the new tokens, moves the row to them and drops the secrets they replace. Google keeps the
// refresh token unless it rotates it; the old one then stays. When the row no longer holds the token this refresh started
// from (a reconnect won the race) nothing is overwritten and the stored token is used.
func (s *GoogleAuthServiceImpl) storeRefreshed(ctx context.Context, from googlemodel.Connection, set *oauth2.Token) (string, time.Time, error) {
	access, expiresAt := set.AccessToken, set.Expiry
	err := s.deps.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, found, err := s.deps.Connections.GetForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrGoogleNotConnected
		}
		if current.AccessSecretID != from.AccessSecretID {
			access, err = s.deps.Secrets.Get(ctx, tx, current.AccessSecretID)
			expiresAt = current.ExpiresAt
			return err
		}
		accessID, err := s.deps.Secrets.Put(ctx, tx, set.AccessToken)
		if err != nil {
			return err
		}
		refreshID, replaced := current.RefreshSecretID, []uuid.UUID{current.AccessSecretID}
		if set.RefreshToken != "" {
			id, err := s.deps.Secrets.Put(ctx, tx, set.RefreshToken)
			if err != nil {
				return err
			}
			if current.RefreshSecretID != nil {
				replaced = append(replaced, *current.RefreshSecretID)
			}
			refreshID = &id
		}
		if err := s.deps.Connections.UpdateTokens(ctx, tx, accessID, refreshID, set.Expiry); err != nil {
			return err
		}
		return s.deleteSecrets(ctx, tx, replaced...)
	})
	return access, expiresAt, err
}

// RevokeAuthorization marks the connection revoked and the org's sources auth_required, then answers
// GOOGLE_AUTH_REQUIRED. It is the one place a confirmed loss of Google access is recorded: a refused refresh grant and
// a Drive 401 both end here. The write is detached from the caller's cancellation, and its failure never hides the answer.
func (s *GoogleAuthServiceImpl) RevokeAuthorization(ctx context.Context) error {
	detached := context.WithoutCancel(ctx)
	err := s.deps.Tx.WithTransaction(detached, func(tx pgx.Tx) error {
		if err := s.deps.Connections.SetStatus(detached, tx, googlemodel.ConnectionRevoked); err != nil {
			return err
		}
		if _, err := s.deps.Sources.MarkAuthRequired(detached, tx); err != nil {
			return err
		}
		return s.record(detached, tx, auditActionRevoked, nil)
	})
	if err != nil && s.deps.Log != nil {
		s.deps.Log.WarnContext(ctx, logStatusWriteFailed, logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
	return errors.ErrGoogleAuthRequired
}

// logRefresh writes the boundary line of one refresh: duration and the catalog code, never a token.
func (s *GoogleAuthServiceImpl) logRefresh(ctx context.Context, elapsed time.Duration, err error) {
	if s.deps.Log == nil {
		return
	}
	attrs := []any{logging.FieldDurationMS, elapsed.Milliseconds()}
	if err != nil {
		s.deps.Log.WarnContext(ctx, logRefreshFailed, append(attrs, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	s.deps.Log.InfoContext(ctx, logRefreshed, attrs...)
}
