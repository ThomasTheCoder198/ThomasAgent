package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// Audit vocabulary of this domain; the values are stored in audit_events and must not change.
const (
	auditActionLogin     = "auth.login"
	AuditActionLoginFail = "auth.login.failed"
	auditTargetUser      = "user"
	auditTargetAuth      = "auth"
)

const ownerBootstrapLockKey = "core.auth.owner"

// AuthService owns the owner account, password login and the session lifecycle.
type AuthService interface {
	// EnsureOwner creates the configured owner once, even when several processes start together.
	EnsureOwner(ctx context.Context) error
	Login(ctx context.Context, email, password string) (model.User, model.IssuedSession, error)
	// Authenticate resolves the session cookie value; the session row decides the tenant.
	Authenticate(ctx context.Context, sessionToken string) (model.User, model.Session, error)
	Logout(ctx context.Context, sessionToken string) error
	RecordFailedLogin(ctx context.Context) error
	PurgeExpiredSessions(ctx context.Context) (int64, error)
	// PurgeExpiredSessionsAcrossTenants is for the periodic system job only.
	PurgeExpiredSessionsAcrossTenants(ctx context.Context) (int64, error)
	// GoogleLoginEnabled tells the login page whether to offer "Sign in with Google".
	GoogleLoginEnabled() bool
	// StartGoogleLogin stores a single-use state and returns Google's URL plus the nonce the controller sets as a cookie.
	StartGoogleLogin(ctx context.Context) (redirectURL, nonce string, err error)
	// CompleteGoogleLogin finishes the callback. nonce is the browser's cookie; it must equal the one stored with the state.
	CompleteGoogleLogin(ctx context.Context, state, code, nonce string) (model.User, model.IssuedSession, error)
}

// passwordChecker is the part of the Argon2id hasher the service uses; tests wrap it to watch the decoy compare.
type passwordChecker interface {
	ready() error
	hash(ctx context.Context, password string) (string, error)
	compare(ctx context.Context, password, encodedHash string) (bool, error)
	compareWithDecoy(ctx context.Context, password string) error
}

type AuthServiceImpl struct {
	users     repository.UserRepo
	sessions  repository.SessionRepo
	db        postgres.TransactionDB
	config    config.AuthConfig
	now       func() time.Time
	passwords passwordChecker
	google    *googleLogin
}

// Option adds an optional capability to the service.
type Option func(*AuthServiceImpl)

func NewAuthService(users repository.UserRepo, sessions repository.SessionRepo, db postgres.TransactionDB, authConfig config.AuthConfig, now func() time.Time, options ...Option) AuthService {
	service := &AuthServiceImpl{
		users:     users,
		sessions:  sessions,
		db:        db,
		config:    authConfig,
		now:       now,
		passwords: newPasswordHasher(authConfig.PasswordHash),
	}
	for _, option := range options {
		option(service)
	}
	return service
}

func (s *AuthServiceImpl) EnsureOwner(ctx context.Context) error {
	if err := s.passwords.ready(); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize bootstrap across processes even when their configured owner emails differ.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, ownerBootstrapLockKey); err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	users := repository.NewUserRepo(tx)
	// Members never count: an invited member must not prevent the owner from being created.
	adminCount, err := users.CountAdmins(ctx)
	if err != nil || adminCount > 0 {
		return err
	}
	if err := s.createOwner(ctx, users); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *AuthServiceImpl) createOwner(ctx context.Context, users repository.UserRepo) error {
	email := model.NormalizeEmail(s.config.OwnerEmail)
	if email == "" || len(s.config.OwnerPassword) < s.config.MinPasswordLength {
		return fmt.Errorf("no owner exists: set CORE_AUTH_OWNER_EMAIL and CORE_AUTH_OWNER_PASSWORD (min %d chars)", s.config.MinPasswordLength)
	}
	passwordHash, err := s.passwords.hash(ctx, s.config.OwnerPassword)
	if err != nil {
		return fmt.Errorf("hash owner password: %w", err)
	}
	_, err = users.CreateUser(ctx, email, passwordHash)
	if stderrors.Is(err, errors.ErrConflict) {
		return nil
	}
	return err
}

func (s *AuthServiceImpl) Login(ctx context.Context, email, password string) (model.User, model.IssuedSession, error) {
	if err := s.passwords.ready(); err != nil {
		return model.User{}, model.IssuedSession{}, err
	}
	user, passwordHash, err := s.users.FindUserByEmail(ctx, model.NormalizeEmail(email))
	if stderrors.Is(err, errors.ErrNotFound) {
		return model.User{}, model.IssuedSession{}, s.rejectWithDecoy(ctx, password)
	}
	if err != nil {
		return model.User{}, model.IssuedSession{}, err
	}
	// Members sign in with Google only. They take the decoy path so the error and the timing match a wrong
	// password, which keeps member emails from being told apart from unknown ones.
	if !user.IsPlatformAdmin() || passwordHash == "" {
		return model.User{}, model.IssuedSession{}, s.rejectWithDecoy(ctx, password)
	}
	matches, err := s.passwords.compare(ctx, password, passwordHash)
	if err != nil {
		return model.User{}, model.IssuedSession{}, fmt.Errorf("compare password: %w", err)
	}
	if !matches {
		return model.User{}, model.IssuedSession{}, errors.ErrAuthInvalidCredentials
	}
	issued, err := s.issueSession(ctx, user)
	if err != nil {
		return model.User{}, model.IssuedSession{}, err
	}
	return user, issued, nil
}

// rejectWithDecoy spends one Argon2id compare and answers like a wrong password, so unknown emails and
// accounts that cannot use a password look identical in error and timing.
func (s *AuthServiceImpl) rejectWithDecoy(ctx context.Context, password string) error {
	if err := s.passwords.compareWithDecoy(ctx, password); err != nil {
		return fmt.Errorf("compare timing hash: %w", err)
	}
	return errors.ErrAuthInvalidCredentials
}

func (s *AuthServiceImpl) RecordFailedLogin(ctx context.Context) error {
	return audit.Record(ctx, s.db, audit.Event{Actor: audit.ActorOwner, Action: AuditActionLoginFail, TargetType: auditTargetAuth})
}

// issueSession stores the session and its login audit row in one transaction.
func (s *AuthServiceImpl) issueSession(ctx context.Context, user model.User) (model.IssuedSession, error) {
	var issued model.IssuedSession
	err := s.inTransaction(ctx, func(tx pgx.Tx) (err error) {
		issued, err = s.issueSessionInTx(ctx, tx, user)
		return err
	})
	if err != nil {
		return model.IssuedSession{}, err
	}
	return issued, nil
}

// inTransaction is postgres.WithTransaction for sign-in: fn's error is returned as is, so a refusal keeps its metric
// outcome, and a failed rollback keeps both causes.
func (s *AuthServiceImpl) inTransaction(ctx context.Context, fn func(tx pgx.Tx) error) (resultErr error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil && !stderrors.Is(err, pgx.ErrTxClosed) && resultErr != nil {
			resultErr = errors.ErrInternalError.WithCause(stderrors.Join(resultErr, err))
		}
	}()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	return nil
}

// issueSessionInTx writes the session and the login audit row into the caller's transaction, so a Google sign-in can
// commit its activations and its session together.
func (s *AuthServiceImpl) issueSessionInTx(ctx context.Context, tx pgx.Tx, user model.User) (model.IssuedSession, error) {
	sessionToken, err := newRandomToken()
	if err != nil {
		return model.IssuedSession{}, err
	}
	csrfToken, err := newRandomToken()
	if err != nil {
		return model.IssuedSession{}, err
	}
	expiresAt := s.now().Add(s.config.SessionTTL)
	if err := s.sessions.CreateSessionInTx(ctx, tx, user.ID, model.HashSessionToken(sessionToken), csrfToken, expiresAt); err != nil {
		return model.IssuedSession{}, err
	}
	loginEvent := audit.Event{Actor: audit.ActorOwner, Action: auditActionLogin, TargetType: auditTargetUser, TargetID: user.ID.String()}
	if err := audit.Record(ctx, tx, loginEvent); err != nil {
		return model.IssuedSession{}, errors.ErrInternalError.WithCause(err)
	}
	return model.IssuedSession{Token: sessionToken, CSRFToken: csrfToken, ExpiresAt: expiresAt}, nil
}

func (s *AuthServiceImpl) Authenticate(ctx context.Context, sessionToken string) (model.User, model.Session, error) {
	if sessionToken == "" {
		return model.User{}, model.Session{}, errors.ErrUnauthenticated
	}
	tokenHash := model.HashSessionToken(sessionToken)
	user, session, err := s.sessions.FindSessionAcrossTenants(ctx, tokenHash)
	if stderrors.Is(err, errors.ErrNotFound) {
		return model.User{}, model.Session{}, errors.ErrUnauthenticated
	}
	if err != nil {
		return model.User{}, model.Session{}, err
	}
	if session.Expired {
		if err := s.sessions.DeleteSession(tenant.WithID(ctx, session.TenantID), tokenHash); err != nil {
			return model.User{}, model.Session{}, errors.ErrInternalError.WithCause(err)
		}
		return model.User{}, model.Session{}, errors.ErrAuthSessionExpired
	}
	return user, session, nil
}

func (s *AuthServiceImpl) Logout(ctx context.Context, sessionToken string) error {
	return s.sessions.DeleteSession(ctx, model.HashSessionToken(sessionToken))
}

func (s *AuthServiceImpl) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	return s.sessions.PurgeExpiredSessions(ctx)
}

func (s *AuthServiceImpl) PurgeExpiredSessionsAcrossTenants(ctx context.Context) (int64, error) {
	return s.sessions.PurgeExpiredSessionsAcrossTenants(ctx)
}
