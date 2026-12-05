package service

import (
	"context"
	stderrors "errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

func TestEnsureOwnerIsIdempotent(t *testing.T) {
	s, _ := newTestService(t)
	require.NoError(t, s.EnsureOwner(tenant.WithID(context.Background(), tenant.PlatformID)))
	_, _, err := s.Login(tenant.WithID(context.Background(), tenant.PlatformID), ownerEmail, ownerPassword)
	require.NoError(t, err)
}

func TestEnsureOwnerConcurrentDifferentEmailsCreatesOneOwner(t *testing.T) {
	pool := pgtest.Start(t)
	services := make([]AuthService, 4)
	for i := range services {
		cfg := config.AuthConfig{OwnerEmail: uuid.NewString() + "@example.com", OwnerPassword: ownerPassword, MinPasswordLength: 12}
		services[i] = NewAuthService(repository.NewUserRepo(pool), repository.NewSessionRepo(pool, 0), pool, cfg, time.Now)
	}
	start := make(chan struct{})
	results := make(chan error, len(services))
	var group sync.WaitGroup
	for _, service := range services {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results <- service.EnsureOwner(tenant.WithID(t.Context(), tenant.PlatformID))
		}()
	}
	close(start)
	group.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	count, err := repository.NewUserRepo(pool).CountAdmins(tenant.WithID(t.Context(), tenant.PlatformID))
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestEnsureOwnerRejectsShortPassword(t *testing.T) {
	pool := pgtest.Start(t)
	cfg := config.AuthConfig{OwnerEmail: ownerEmail, OwnerPassword: "short", SessionTTL: time.Hour, MinPasswordLength: 12}
	err := NewAuthService(repository.NewUserRepo(pool), repository.NewSessionRepo(pool, 0), pool, cfg, time.Now).EnsureOwner(tenant.WithID(context.Background(), tenant.PlatformID))
	require.ErrorContains(t, err, "CORE_AUTH_OWNER_PASSWORD")
}

func TestLoginIssuesSessionThatAuthenticates(t *testing.T) {
	s, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	user, issued, err := s.Login(ctx, "  Thomas@Example.com ", ownerPassword)
	require.NoError(t, err)
	require.Equal(t, ownerEmail, user.Email)
	require.NotEmpty(t, issued.Token)
	require.NotEmpty(t, issued.CSRFToken)

	got, sess, err := s.Authenticate(ctx, issued.Token)
	require.NoError(t, err)
	require.Equal(t, user.ID, got.ID)
	require.Equal(t, issued.CSRFToken, sess.CSRFToken)
}

func TestLoginErrorsAreUniform(t *testing.T) {
	s, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	_, _, errWrongPass := s.Login(ctx, ownerEmail, "wrong password!!")
	_, _, errUnknown := s.Login(ctx, "nobody@example.com", ownerPassword)
	require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, errWrongPass))
	require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, errUnknown))
}

func TestFailedLoginAuditContainsNoCredentials(t *testing.T) {
	service, _ := newTestService(t)
	_, _, err := service.Login(tenant.WithID(context.Background(), tenant.PlatformID), ownerEmail, "incorrect password")
	require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, err))
	require.NoError(t, service.RecordFailedLogin(tenant.WithID(t.Context(), tenant.PlatformID)))
	var targetID string
	var metadata []byte
	require.NoError(t, service.db.QueryRow(tenant.WithID(context.Background(), tenant.PlatformID), `SELECT target_id, metadata FROM audit_events WHERE action = 'auth.login.failed'`).Scan(&targetID, &metadata))
	require.Empty(t, targetID)
	require.JSONEq(t, `{}`, string(metadata))
	require.NotContains(t, string(metadata), "incorrect password")
}

func TestExpiredSessionIsRejected(t *testing.T) {
	s, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	_, issued, err := s.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	_, err = s.db.Exec(ctx, `UPDATE sessions SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, model.HashSessionToken(issued.Token))
	require.NoError(t, err)
	_, _, err = s.Authenticate(ctx, issued.Token)
	require.Equal(t, errors.CodeAuthSessionExpired, codeOf(t, err))
}

func TestAuthenticateRefreshesLastSeen(t *testing.T) {
	service, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	_, issued, err := service.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	_, err = service.db.Exec(ctx, `UPDATE sessions SET last_seen_at = '2000-01-01' WHERE token_hash = $1`, model.HashSessionToken(issued.Token))
	require.NoError(t, err)
	_, _, err = service.Authenticate(ctx, issued.Token)
	require.NoError(t, err)
	var lastSeen time.Time
	require.NoError(t, service.db.QueryRow(ctx, `SELECT last_seen_at FROM sessions WHERE token_hash = $1`, model.HashSessionToken(issued.Token)).Scan(&lastSeen))
	require.True(t, lastSeen.After(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)))
}

func TestPurgeExpiredSessionsOnlyDeletesExpiredPlatformSessions(t *testing.T) {
	service, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	user, _, err := service.users.FindUserByEmail(ctx, ownerEmail)
	require.NoError(t, err)
	require.NoError(t, service.sessions.CreateSession(ctx, user.ID, []byte("expired-platform-session-hash"), "csrf", time.Now().Add(-time.Hour)))
	_, err = service.db.Exec(ctx, `INSERT INTO users (tenant_id, email, password_hash, kind) VALUES ('other', 'other@example.com', 'hash', 'platform_admin')`)
	require.NoError(t, err)
	deleted, err := service.PurgeExpiredSessions(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
}

func TestLogoutInvalidatesSession(t *testing.T) {
	s, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	_, issued, _ := s.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, s.Logout(ctx, issued.Token))
	_, _, err := s.Authenticate(ctx, issued.Token)
	require.Equal(t, errors.CodeUnauthenticated, codeOf(t, err))
}

func TestLoginAuditFailureRollsBackWithoutCompensatingDelete(t *testing.T) {
	service, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	_, err := service.db.Exec(ctx, `CREATE FUNCTION reject_session_delete() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'rollback must not issue DELETE'; END $$;
		CREATE TRIGGER reject_session_delete BEFORE DELETE ON sessions FOR EACH ROW EXECUTE FUNCTION reject_session_delete()`)
	require.NoError(t, err)
	auditErr := stderrors.New("test audit insert failure")
	service.db.inner = failingExecDB{DBTX: service.db.inner, statement: "INSERT INTO audit_events", failure: auditErr}
	user, issued, err := service.Login(ctx, ownerEmail, ownerPassword)
	require.ErrorIs(t, err, auditErr)
	require.Equal(t, model.User{}, user)
	require.Equal(t, model.IssuedSession{}, issued)
	var count int
	require.NoError(t, service.pool.QueryRow(ctx, "SELECT count(*) FROM sessions").Scan(&count))
	require.Zero(t, count)
	require.NotContains(t, err.Error(), ownerPassword)
}

func TestExpiredSessionCleanupFailureReturnsInternalErrorAndCause(t *testing.T) {
	service, _ := newTestService(t)
	ctx := tenant.WithID(context.Background(), tenant.PlatformID)
	_, issued, err := service.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	_, err = service.db.Exec(ctx, `UPDATE sessions SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, model.HashSessionToken(issued.Token))
	require.NoError(t, err)
	cleanupErr := stderrors.New("test expired session deletion failure")
	service.repositoryDB.inner = failingExecDB{DBTX: service.repositoryDB.inner, statement: "DELETE FROM sessions", failure: cleanupErr}
	user, session, err := service.Authenticate(ctx, issued.Token)
	require.ErrorIs(t, err, cleanupErr)
	require.Equal(t, errors.CodeInternalError, codeOf(t, err))
	require.Equal(t, model.User{}, user)
	require.Equal(t, model.Session{}, session)
	require.NotContains(t, err.Error(), issued.Token)
	require.NotContains(t, err.Error(), issued.CSRFToken)
	require.NotContains(t, err.Error(), ownerPassword)
}

func TestLoginAuditFailureRejectsAndCleansSession(t *testing.T) {
	TestLoginAuditFailureRollsBackWithoutCompensatingDelete(t)
}

func TestLoginAuditAndCleanupFailuresAreRetained(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	auditErr := stderrors.New("audit write failed")
	cleanupErr := stderrors.New("transaction cleanup failed")
	svc.db.inner = rollbackFailureDB{TransactionDB: failingExecDB{DBTX: svc.db.inner, statement: "INSERT INTO audit_events", failure: auditErr}, failure: cleanupErr}
	user, issued, err := svc.Login(ctx, ownerEmail, ownerPassword)
	require.ErrorIs(t, err, auditErr)
	require.ErrorIs(t, err, cleanupErr)
	require.Equal(t, model.User{}, user)
	require.Equal(t, model.IssuedSession{}, issued)
	var count int
	require.NoError(t, svc.pool.QueryRow(ctx, `SELECT count(*) FROM sessions`).Scan(&count))
	require.Zero(t, count)
	require.NotContains(t, err.Error(), ownerPassword)
}

func TestAuthenticate_UsesDatabaseExpiryDespiteClockSkew(t *testing.T) {
	service, clock := newTestService(t)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	_, valid, err := service.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	_, expired, err := service.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	clock.t = clock.t.Add(24 * time.Hour)
	_, _, err = service.Authenticate(ctx, valid.Token)
	require.NoError(t, err, "a valid DB session must survive an app clock ahead of DB")
	_, err = service.db.Exec(ctx, `UPDATE sessions SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, model.HashSessionToken(expired.Token))
	require.NoError(t, err)
	clock.t = clock.t.Add(-48 * time.Hour)
	_, _, err = service.Authenticate(ctx, expired.Token)
	require.Equal(t, errors.CodeAuthSessionExpired, codeOf(t, err))
	var count int
	require.NoError(t, service.db.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE token_hash=$1`, model.HashSessionToken(expired.Token)).Scan(&count))
	require.Zero(t, count)
}

func TestFailedLogin_DoesNotWriteUnboundedAuditRows(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	for range 3 {
		_, _, err := svc.Login(ctx, ownerEmail, "incorrect-password")
		require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, err))
	}
	var count int
	require.NoError(t, svc.db.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='auth.login.failed'`).Scan(&count))
	require.Zero(t, count, "ordinary failed attempts must not persist an audit row")
	svc.db.inner = failingExecDB{DBTX: svc.db.inner, statement: "INSERT INTO audit_events", failure: stderrors.New("audit unavailable")}
	_, _, err := svc.Login(ctx, ownerEmail, "incorrect-password")
	require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, err))
}

func TestEnsureOwner_IgnoresMembersWhenCounting(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	users := repository.NewUserRepo(pool)
	_, err := users.InsertMember(ctx, "member@example.com", "Member", "")
	require.NoError(t, err)
	cfg := config.AuthConfig{OwnerEmail: ownerEmail, OwnerPassword: ownerPassword, SessionTTL: time.Hour, MinPasswordLength: 12}
	svc := NewAuthService(users, repository.NewSessionRepo(pool, 0), pool, cfg, time.Now)

	require.NoError(t, svc.EnsureOwner(ctx))

	admins, err := users.CountAdmins(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, admins, "a member row must not stop the owner bootstrap")
}

func TestEnsureOwner_FreshDBCreatesPlatformAdminWhoCanLogIn(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	cfg := config.AuthConfig{OwnerEmail: ownerEmail, OwnerPassword: ownerPassword, SessionTTL: time.Hour, MinPasswordLength: 12}
	svc := NewAuthService(repository.NewUserRepo(pool), repository.NewSessionRepo(pool, 0), pool, cfg, time.Now)

	require.NoError(t, svc.EnsureOwner(ctx))

	var kind string
	require.NoError(t, pool.QueryRow(ctx, `SELECT kind FROM users WHERE email = $1`, ownerEmail).Scan(&kind))
	require.Equal(t, string(model.KindPlatformAdmin), kind)
	user, issued, err := svc.Login(ctx, ownerEmail, ownerPassword)
	require.NoError(t, err)
	require.Equal(t, model.KindPlatformAdmin, user.Kind)
	require.NotEmpty(t, issued.Token)
	authenticated, _, err := svc.Authenticate(ctx, issued.Token)
	require.NoError(t, err)
	require.Equal(t, model.KindPlatformAdmin, authenticated.Kind)
}

// decoySpy counts the decoy compares and the real ones so a test can tell which path Login took.
type decoySpy struct {
	passwordChecker
	decoyCalls   int
	compareCalls int
}

func (s *decoySpy) compareWithDecoy(ctx context.Context, password string) error {
	s.decoyCalls++
	return s.passwordChecker.compareWithDecoy(ctx, password)
}

func (s *decoySpy) compare(ctx context.Context, password, encodedHash string) (bool, error) {
	s.compareCalls++
	return s.passwordChecker.compare(ctx, password, encodedHash)
}

func TestLogin_MemberEmailIsInvalidCredentialsWithDecoy(t *testing.T) {
	s, _ := newTestService(t)
	ctx := tenant.WithID(t.Context(), tenant.PlatformID)
	_, err := s.users.InsertMember(ctx, "member@example.com", "Member", "")
	require.NoError(t, err)
	impl := s.AuthService.(*AuthServiceImpl)
	spy := &decoySpy{passwordChecker: impl.passwords}
	impl.passwords = spy

	_, _, errWrong := s.Login(ctx, ownerEmail, "wrong password!!")
	wrongDecoyCalls, wrongCompareCalls := spy.decoyCalls, spy.compareCalls
	_, _, errMember := s.Login(ctx, "  Member@Example.com ", ownerPassword)

	require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, errWrong))
	require.Equal(t, errors.CodeAuthInvalidCredentials, codeOf(t, errMember))
	require.Equal(t, errWrong.Error(), errMember.Error())
	require.Equal(t, 0, wrongDecoyCalls, "a wrong admin password uses the real hash")
	require.Equal(t, 1, spy.decoyCalls, "a member takes the decoy compare so the timing matches")
	require.Equal(t, 1, wrongCompareCalls)
	require.Equal(t, wrongCompareCalls, spy.compareCalls, "the member path must not compare against a stored hash")
}
