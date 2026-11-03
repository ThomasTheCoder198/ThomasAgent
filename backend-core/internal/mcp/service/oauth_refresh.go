package service

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	// refreshLockPrefix names the per-server lock; the server id is unique across orgs.
	refreshLockPrefix = "lock:mcp-oauth:"
	// refreshLockPoll is how often a run that lost the lock looks for the winner's token. It is a fixed pacing, not a
	// tunable: the wait itself is bounded by OAuthFlow.LockTTL.
	refreshLockPoll = 100 * time.Millisecond

	logTokenRefreshed     = "mcp oauth token refreshed"
	logTokenRefreshFailed = "mcp oauth token refresh failed"
	logStatusWriteFailed  = "mcp oauth status write failed"
	logServerField        = "server"
)

// OAuthRefresher trades a refresh token for new tokens; client.OAuthTokenClient implements it.
type OAuthRefresher interface {
	Refresh(ctx context.Context, req mcpmodel.TokenRefresh) (mcpmodel.OAuthTokenSet, error)
}

// RefreshLocker is a lock that spans core processes, so a serve and a worker never refresh one server at once (a
// rotating refresh token would be spent twice). Lock answers acquired=false when another holder has it; the lock
// expires after ttl on its own, and release gives it back early.
type RefreshLocker interface {
	Lock(ctx context.Context, key string, ttl time.Duration) (release func(), acquired bool, err error)
}

// AccessToken decrypts the stored access token on every call and never caches it. A token inside the refresh skew of
// its expiry is refreshed first. A server that was never connected, or whose token left the vault, needs authorization.
func (s *OAuthServiceImpl) AccessToken(ctx context.Context, server mcpmodel.Server) (string, error) {
	if !s.flowReady {
		return "", errors.ErrMCPAuthRequired
	}
	token, value, err := s.readToken(ctx, server.ID)
	if err != nil {
		return "", err
	}
	if !token.NeedsRefresh(s.flow.Now(), s.flow.RefreshSkew) {
		return value, nil
	}
	return s.refresh(ctx, server, token, value, false)
}

// RenewAccessToken refreshes now, without looking at the expiry: the server answered 401 to the token, so whatever its
// lifetime says it is dead.
func (s *OAuthServiceImpl) RenewAccessToken(ctx context.Context, server mcpmodel.Server) error {
	if !s.flowReady {
		return errors.ErrMCPAuthRequired
	}
	token, value, err := s.readToken(ctx, server.ID)
	if err != nil {
		return err
	}
	_, err = s.refresh(ctx, server, token, value, true)
	return err
}

// readToken returns the stored token row and the decrypted access token.
func (s *OAuthServiceImpl) readToken(ctx context.Context, serverID uuid.UUID) (mcpmodel.OAuthToken, string, error) {
	var token mcpmodel.OAuthToken
	var value string
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		stored, found, err := s.flow.Tokens.Get(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrMCPAuthRequired
		}
		token = stored
		value, err = s.secrets.Get(ctx, tx, stored.AccessSecretID)
		return err
	})
	if stderrors.Is(err, errors.ErrVaultSecretNotFound) {
		return mcpmodel.OAuthToken{}, "", errors.ErrMCPAuthRequired
	}
	return token, value, err
}

// refresh runs one refresh under the server's lock. seen is the token the caller found stale: when the lock turns out to
// guard a token that is no longer it, another run already refreshed and its result is used instead.
func (s *OAuthServiceImpl) refresh(ctx context.Context, server mcpmodel.Server, seen mcpmodel.OAuthToken, seenValue string, force bool) (string, error) {
	release, adopted, adoptedValue, err := s.acquireRefresh(ctx, server.ID, seen)
	if err != nil {
		return "", err
	}
	if adopted {
		return adoptedValue, nil
	}
	defer release()
	// Read again under the lock: a refresh that finished between the caller's read and the lock is already stored.
	token, value, err := s.readToken(ctx, server.ID)
	if err != nil {
		return "", err
	}
	if token.AccessSecretID != seen.AccessSecretID {
		return value, nil
	}
	return s.renew(ctx, server, token, value, force)
}

// acquireRefresh takes the lock or, while another run holds it, waits for that run's token to appear. adopted reports
// the second case. Without a Locker it returns at once with a no-op release.
func (s *OAuthServiceImpl) acquireRefresh(ctx context.Context, serverID uuid.UUID, seen mcpmodel.OAuthToken) (release func(), adopted bool, value string, err error) {
	if s.flow.Locker == nil {
		return func() {}, false, "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, s.flow.LockTTL)
	defer cancel()
	key := refreshLockPrefix + serverID.String()
	for {
		release, acquired, err := s.flow.Locker.Lock(ctx, key, s.flow.LockTTL)
		if err != nil {
			return nil, false, "", err
		}
		if acquired {
			return release, false, "", nil
		}
		token, current, err := s.readToken(ctx, serverID)
		if err != nil {
			return nil, false, "", err
		}
		if token.AccessSecretID != seen.AccessSecretID {
			return nil, true, current, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, "", errors.ErrMCPUnavailable
		case <-time.After(refreshLockPoll):
		}
	}
}

// renew asks the authorization server for a new token. A refused grant sends the server to auth_required and deletes
// nothing (the operator's reconnect replaces the rows). A token endpoint that cannot be reached is not a verdict: a
// token that still has life left keeps working and the next call tries again.
func (s *OAuthServiceImpl) renew(ctx context.Context, server mcpmodel.Server, token mcpmodel.OAuthToken, value string, force bool) (string, error) {
	usable := !force && !token.Expired(s.flow.Now())
	if token.RefreshSecretID == nil || s.flow.Refresher == nil {
		if usable {
			return value, nil
		}
		return "", s.requireAuthorization(ctx, server)
	}
	req, err := s.refreshRequest(ctx, server.ID, token)
	switch {
	case stderrors.Is(err, errors.ErrVaultSecretNotFound) || stderrors.Is(err, errors.ErrMCPAuthRequired):
		return "", s.requireAuthorization(ctx, server)
	case err != nil:
		return "", err
	}
	start := time.Now()
	set, err := s.flow.Refresher.Refresh(ctx, req)
	if err != nil {
		s.logRefresh(ctx, server, time.Since(start), err)
		return s.refreshFailed(ctx, server, err, usable, value)
	}
	access, err := s.storeRefreshed(ctx, server.ID, token, set)
	if err != nil {
		return "", err
	}
	s.logRefresh(ctx, server, time.Since(start), nil)
	return access, nil
}

// refreshFailed decides what a failed refresh means: a refused grant needs authorization, anything else leaves a token
// that is still usable in service and fails an expired one with the endpoint's own error.
func (s *OAuthServiceImpl) refreshFailed(ctx context.Context, server mcpmodel.Server, err error, usable bool, value string) (string, error) {
	switch {
	case stderrors.Is(err, errors.ErrMCPOAuthFailed):
		return "", s.requireAuthorization(ctx, server)
	case usable:
		return value, nil
	default:
		return "", err
	}
}

// refreshRequest reads the refresh token and the client credentials fresh, outside the network call that follows.
func (s *OAuthServiceImpl) refreshRequest(ctx context.Context, serverID uuid.UUID, token mcpmodel.OAuthToken) (mcpmodel.TokenRefresh, error) {
	var req mcpmodel.TokenRefresh
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		client, found, err := s.clients.Get(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if !found || client.NeedsClient() {
			return errors.ErrMCPAuthRequired
		}
		req = mcpmodel.TokenRefresh{TokenEndpoint: client.TokenEndpoint, ClientID: client.ClientID}
		if client.ClientSecretID != nil {
			if req.ClientSecret, err = s.secrets.Get(ctx, tx, *client.ClientSecretID); err != nil {
				return err
			}
		}
		req.RefreshToken, err = s.secrets.Get(ctx, tx, *token.RefreshSecretID)
		return err
	})
	return req, err
}

// storeRefreshed vaults the new tokens, moves the row to them and drops the secrets they replace. An authorization
// server that rotates refresh tokens names a new one; one that does not keeps the old, which stays in the vault.
// When the row no longer holds the token this refresh started from (a reconnect won the race) nothing is overwritten
// and the stored token is used.
func (s *OAuthServiceImpl) storeRefreshed(ctx context.Context, serverID uuid.UUID, from mcpmodel.OAuthToken, set mcpmodel.OAuthTokenSet) (string, error) {
	access := set.AccessToken
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, err := s.servers.GetForUpdate(ctx, tx, serverID)
		if err != nil {
			return err
		}
		current, found, err := s.flow.Tokens.Get(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if !found {
			return errors.ErrMCPAuthRequired
		}
		if current.AccessSecretID != from.AccessSecretID {
			access, err = s.secrets.Get(ctx, tx, current.AccessSecretID)
			return err
		}
		if err := s.swapTokens(ctx, tx, serverID, current, set); err != nil {
			return err
		}
		if server.Status != mcpmodel.StatusAuthRequired {
			return nil
		}
		// A reconnect-free recovery (the token endpoint came back): the next test or sync decides the health.
		server.Status, server.LastErrorCode = mcpmodel.StatusUnknown, ""
		return s.servers.Update(ctx, tx, server)
	})
	return access, err
}

// swapTokens vaults the new tokens, moves the row to them and drops the secrets they replace.
func (s *OAuthServiceImpl) swapTokens(ctx context.Context, tx pgx.Tx, serverID uuid.UUID, current mcpmodel.OAuthToken, set mcpmodel.OAuthTokenSet) error {
	accessID, err := s.secrets.Put(ctx, tx, set.AccessToken)
	if err != nil {
		return err
	}
	refreshID, replaced := current.RefreshSecretID, []uuid.UUID{current.AccessSecretID}
	if set.RefreshToken != "" {
		id, err := s.secrets.Put(ctx, tx, set.RefreshToken)
		if err != nil {
			return err
		}
		if current.RefreshSecretID != nil {
			replaced = append(replaced, *current.RefreshSecretID)
		}
		refreshID = &id
	}
	scope := set.Scope
	if scope == "" {
		scope = current.Scope
	}
	if err := s.flow.Tokens.Upsert(ctx, tx, serverID, accessID, refreshID, set.ExpiresAt, scope); err != nil {
		return err
	}
	return s.deleteSecrets(ctx, tx, replaced...)
}

// requireAuthorization writes auth_required on the server and answers MCP_AUTH_REQUIRED. The write is detached from the
// caller's cancellation (a Stop must not leave the old status) and its failure never hides the answer.
func (s *OAuthServiceImpl) requireAuthorization(ctx context.Context, server mcpmodel.Server) error {
	detached := context.WithoutCancel(ctx)
	err := s.tx.WithTransaction(detached, func(tx pgx.Tx) error {
		return s.servers.UpdateStatus(detached, tx, server.ID, mcpmodel.StatusUpdate{Status: mcpmodel.StatusAuthRequired,
			LastErrorCode: string(errors.CodeMCPAuthRequired), CheckedAt: s.flow.Now().UTC()})
	})
	if err != nil && s.flow.Log != nil {
		s.flow.Log.WarnContext(ctx, logStatusWriteFailed, logServerField, server.Slug, logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
	return errors.ErrMCPAuthRequired
}

// logRefresh writes the boundary line of one refresh: the server's slug, duration and the catalog code, never a token.
func (s *OAuthServiceImpl) logRefresh(ctx context.Context, server mcpmodel.Server, elapsed time.Duration, err error) {
	if s.flow.Log == nil {
		return
	}
	attrs := []any{logServerField, server.Slug, logging.FieldDurationMS, elapsed.Milliseconds()}
	if err != nil {
		s.flow.Log.WarnContext(ctx, logTokenRefreshFailed, append(attrs, logging.FieldErrorCode, string(errors.CodeOf(err)))...)
		return
	}
	s.flow.Log.InfoContext(ctx, logTokenRefreshed, attrs...)
}
