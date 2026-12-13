package service

import (
	"context"
	"crypto/subtle"
	stderrors "errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/actor"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// Audit metadata of Google sign-in; the values are stored in audit_events and must not change. The action and target
// are membermodel.AuditActionActivate and AuditTargetMember, shared with member management.
const (
	auditMetaVia   = "via"
	auditViaGoogle = "google"
)

// GoogleSignIn is what the service needs from Google, declared here by its consumer. auth/client adapts the shared
// OAuth client to it.
type GoogleSignIn interface {
	NewVerifier() string
	AuthorizationURL(state, verifier string) string
	// Identity exchanges the code with the PKCE verifier and reads the verified identity.
	Identity(ctx context.Context, code, verifier string) (model.GoogleIdentity, error)
}

// LoginStateStore keeps the state between start and callback; Take is single use.
type LoginStateStore interface {
	Put(ctx context.Context, state string, entry model.LoginState, ttl time.Duration) error
	Take(ctx context.Context, state string) (model.LoginState, bool, error)
}

// LoginMemberships is the slice of the membership repository that sign-in reads and writes. It is bound to the
// sign-in transaction through GoogleLoginDeps.Members.
type LoginMemberships interface {
	LockUser(ctx context.Context, userID uuid.UUID) error
	FindInvitesAcrossTenants(ctx context.Context, email string) ([]membermodel.Member, error)
	ActivateInvitesAcrossTenants(ctx context.Context, email string, userID uuid.UUID, now time.Time) (int, error)
	FindMembershipsAcrossTenants(ctx context.Context, userID uuid.UUID) ([]membermodel.Member, error)
	CountMembershipsAcrossTenants(ctx context.Context, userID uuid.UUID) (int, error)
}

// LoginRecorder counts callbacks by outcome; it may be nil.
type LoginRecorder interface {
	ObserveAuthGoogleLogin(outcome string)
}

// GoogleLoginDeps wires member sign-in. A service built without it answers GoogleLoginEnabled() == false.
type GoogleLoginDeps struct {
	Client   GoogleSignIn
	States   LoginStateStore
	Members  func(postgres.DBTX) LoginMemberships
	Recorder LoginRecorder
	Log      *slog.Logger
	StateTTL time.Duration
}

// WithGoogleLogin enables member sign-in.
func WithGoogleLogin(deps GoogleLoginDeps) Option {
	return func(s *AuthServiceImpl) { s.google = &googleLogin{GoogleLoginDeps: deps} }
}

type googleLogin struct{ GoogleLoginDeps }

// loginFailure carries the metric outcome next to the error the browser is told.
type loginFailure struct {
	outcome string
	err     error
}

func (f *loginFailure) Error() string { return f.err.Error() }
func (f *loginFailure) Unwrap() error { return f.err }

func refuse(outcome string, err error) error { return &loginFailure{outcome: outcome, err: err} }

func (s *AuthServiceImpl) GoogleLoginEnabled() bool { return s.google != nil }

func (s *AuthServiceImpl) StartGoogleLogin(ctx context.Context) (string, string, error) {
	if s.google == nil {
		return "", "", errors.ErrGoogleNotConnected
	}
	state, err := newRandomToken()
	if err != nil {
		return "", "", errors.ErrInternalError.WithCause(err)
	}
	nonce, err := newRandomToken()
	if err != nil {
		return "", "", errors.ErrInternalError.WithCause(err)
	}
	verifier := s.google.Client.NewVerifier()
	if err := s.google.States.Put(ctx, state, model.LoginState{Verifier: verifier, Nonce: nonce}, s.google.StateTTL); err != nil {
		return "", "", errors.ErrInternalError.WithCause(err)
	}
	return s.google.Client.AuthorizationURL(state, verifier), nonce, nil
}

func (s *AuthServiceImpl) CompleteGoogleLogin(ctx context.Context, state, code, nonce string) (model.User, model.IssuedSession, error) {
	if s.google == nil {
		return model.User{}, model.IssuedSession{}, errors.ErrGoogleNotConnected
	}
	ctx = tenant.WithID(ctx, tenant.PlatformID)
	user, issued, err := s.completeGoogleLogin(ctx, state, code, nonce)
	if err == nil {
		s.google.observe(metrics.AuthGoogleSuccess)
		return user, issued, nil
	}
	var failure *loginFailure
	if !stderrors.As(err, &failure) {
		failure = &loginFailure{outcome: metrics.AuthGoogleError, err: err}
	}
	s.google.observe(failure.outcome)
	// One WARN per refusal with the outcome only: an email, a sub or a code in the log would identify the person.
	if s.google.Log != nil && failure.outcome != metrics.AuthGoogleError {
		s.google.Log.WarnContext(ctx, "google sign-in refused", slog.String(logging.FieldEvent, "auth.google_login.refused"), slog.String(logging.FieldOutcome, failure.outcome))
	}
	return model.User{}, model.IssuedSession{}, errors.Normalize(failure.err)
}

func (g *googleLogin) observe(outcome string) {
	if g.Recorder != nil {
		g.Recorder.ObserveAuthGoogleLogin(outcome)
	}
}

func (s *AuthServiceImpl) completeGoogleLogin(ctx context.Context, state, code, nonce string) (model.User, model.IssuedSession, error) {
	// The state is consumed first, so any later refusal (wrong nonce, bad code) still spends it.
	stored, found, err := s.google.States.Take(ctx, state)
	if err != nil {
		return model.User{}, model.IssuedSession{}, errors.ErrInternalError.WithCause(err)
	}
	if !found || state == "" {
		return model.User{}, model.IssuedSession{}, refuse(metrics.AuthGoogleStateInvalid, errors.ErrGoogleOAuthFailed)
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(nonce), []byte(stored.Nonce)) != 1 {
		return model.User{}, model.IssuedSession{}, refuse(metrics.AuthGoogleNonceMismatch, errors.ErrGoogleOAuthFailed)
	}
	if code == "" {
		return model.User{}, model.IssuedSession{}, refuse(metrics.AuthGoogleExchangeFailed, errors.ErrGoogleOAuthFailed)
	}
	identity, err := s.google.Client.Identity(ctx, code, stored.Verifier)
	if err != nil {
		return model.User{}, model.IssuedSession{}, refuse(metrics.AuthGoogleExchangeFailed, errors.ErrGoogleOAuthFailed.WithCause(err))
	}
	if !identity.EmailVerified {
		return model.User{}, model.IssuedSession{}, refuse(metrics.AuthGoogleUnverifiedEmail, errors.ErrAuthNotInvited)
	}
	return s.signInMember(ctx, identity)
}

// signInMember binds or creates the user, activates every pending invitation of the email and issues the session in one
// transaction, so a refusal leaves no user, no binding and no session behind.
func (s *AuthServiceImpl) signInMember(ctx context.Context, identity model.GoogleIdentity) (_ model.User, _ model.IssuedSession, resultErr error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return model.User{}, model.IssuedSession{}, errors.ErrInternalError.WithCause(err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil && !stderrors.Is(err, pgx.ErrTxClosed) && resultErr != nil {
			resultErr = errors.ErrInternalError.WithCause(stderrors.Join(resultErr, err))
		}
	}()
	email := model.NormalizeEmail(identity.Email)
	user, err := s.resolveMemberUser(ctx, tx, identity, email)
	if err != nil {
		return model.User{}, model.IssuedSession{}, err
	}
	ctx = actor.WithActor(ctx, actor.UserPrefix+user.ID.String())
	if err := s.activateInvites(ctx, tx, user, email); err != nil {
		return model.User{}, model.IssuedSession{}, err
	}
	issued, err := s.issueSessionInTx(ctx, tx, user)
	if err != nil {
		return model.User{}, model.IssuedSession{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return model.User{}, model.IssuedSession{}, errors.ErrInternalError.WithCause(err)
	}
	return user, issued, nil
}

// resolveMemberUser finds the member by the Google sub, then by email; only a first sign-in creates the user.
// The admin never signs in this way, and an email whose user is bound to another Google account is refused.
func (s *AuthServiceImpl) resolveMemberUser(ctx context.Context, tx pgx.Tx, identity model.GoogleIdentity, email string) (model.User, error) {
	users := repository.NewUserRepo(tx)
	user, bySub, err := users.FindUserByGoogleSubAcrossTenants(ctx, identity.Subject)
	if err != nil {
		return model.User{}, errors.ErrInternalError.WithCause(err)
	}
	if bySub {
		return s.lockMember(ctx, tx, user)
	}
	user, _, err = users.FindUserByEmail(ctx, email)
	switch {
	case stderrors.Is(err, errors.ErrNotFound):
		created, err := users.InsertMember(ctx, email, identity.Name, identity.Subject)
		if err != nil {
			return model.User{}, errors.ErrInternalError.WithCause(err)
		}
		return created, nil
	case err != nil:
		return model.User{}, errors.ErrInternalError.WithCause(err)
	case user.IsPlatformAdmin():
		return model.User{}, refuse(metrics.AuthGoogleAdminRefused, errors.ErrAuthNotInvited)
	case user.GoogleSub != nil:
		// Same email, other Google account: the account was recreated or the email changed hands. The admin removes
		// and re-invites to bind the new one (spec 4.3).
		return model.User{}, refuse(metrics.AuthGoogleSubMismatch, errors.ErrAuthNotInvited)
	}
	if _, err := s.lockMember(ctx, tx, user); err != nil {
		return model.User{}, err
	}
	if err := users.BindGoogleSub(ctx, user.ID, identity.Subject); err != nil {
		return model.User{}, errors.ErrInternalError.WithCause(err)
	}
	return user, nil
}

// lockMember serializes this sign-in with a removal of the same user, which holds the same row lock.
func (s *AuthServiceImpl) lockMember(ctx context.Context, tx pgx.Tx, user model.User) (model.User, error) {
	if user.IsPlatformAdmin() {
		return model.User{}, refuse(metrics.AuthGoogleAdminRefused, errors.ErrAuthNotInvited)
	}
	if err := s.google.Members(tx).LockUser(ctx, user.ID); err != nil {
		return model.User{}, errors.ErrInternalError.WithCause(err)
	}
	return user, nil
}

// activateInvites turns every unexpired invitation of the email into a membership of this user, with one audit row per
// org, then checks that the user ends up with access to at least one live org.
func (s *AuthServiceImpl) activateInvites(ctx context.Context, tx pgx.Tx, user model.User, email string) error {
	members := s.google.Members(tx)
	now := s.now()
	invites, err := members.FindInvitesAcrossTenants(ctx, email)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	pending := unexpired(invites, now)
	activated, err := members.ActivateInvitesAcrossTenants(ctx, email, user.ID, now)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	if activated != len(pending) {
		return errors.ErrInternalError.WithCause(errors.ErrInviteChangedDuringSignIn)
	}
	for _, invite := range pending {
		event := audit.Event{Action: membermodel.AuditActionActivate, TargetType: membermodel.AuditTargetMember, TargetID: invite.ID.String(), Metadata: map[string]any{auditMetaVia: auditViaGoogle}}
		if err := audit.Record(tenant.WithID(ctx, invite.OrgID), tx, event); err != nil {
			return errors.ErrInternalError.WithCause(err)
		}
	}
	return s.requireLiveMembership(ctx, members, user)
}

// unexpired keeps the invitations that Activate will take: the repository returns lapsed ones too.
func unexpired(invites []membermodel.Member, now time.Time) []membermodel.Member {
	var pending []membermodel.Member
	for _, invite := range invites {
		if invite.EffectiveStatus(now) == membermodel.StatusInvited {
			pending = append(pending, invite)
		}
	}
	return pending
}

// requireLiveMembership refuses a user with no active membership in a live org. A member whose every org is deleted
// gets a different metric outcome than an uninvited email, but the same answer.
func (s *AuthServiceImpl) requireLiveMembership(ctx context.Context, members LoginMemberships, user model.User) error {
	live, err := members.FindMembershipsAcrossTenants(ctx, user.ID)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	if len(live) > 0 {
		return nil
	}
	total, err := members.CountMembershipsAcrossTenants(ctx, user.ID)
	if err != nil {
		return errors.ErrInternalError.WithCause(err)
	}
	if total > 0 {
		return refuse(metrics.AuthGoogleNoLiveOrg, errors.ErrAuthNotInvited)
	}
	return refuse(metrics.AuthGoogleNotInvited, errors.ErrAuthNotInvited)
}
