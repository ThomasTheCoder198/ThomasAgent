// Package service holds the membership rules: who may invite, change and remove members, and what an invite sets in
// motion.
package service

import (
	"context"
	stderrors "errors"
	"net/mail"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	fieldEmail = "email"
	// maxEmailLength is the RFC 5321 limit on an address.
	maxEmailLength = 254
)

// TxRunner opens the transaction a write runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// UserFinder tells whether an email belongs to a platform-tenant user; auth's UserRepo implements it.
type UserFinder interface {
	FindUserByEmail(ctx context.Context, email string) (authmodel.User, string, error)
}

// OutboxEnqueuer stores a job in the caller's transaction; platformjobs.EnqueueOutbox implements it.
type OutboxEnqueuer func(ctx context.Context, q platformjobs.Execer, stream string, payload any) (string, error)

// MemberService manages the members of the org in ctx. Every method reads the acting principal from PrincipalReader.
type MemberService interface {
	List(ctx context.Context, q string, params pagination.Params) (pagination.Page[model.Member], error)
	// Invite stores a pending member and, when mail is configured, queues the invitation email in the same transaction.
	Invite(ctx context.Context, email string, perms []string, locale string) (model.Member, error)
	UpdatePermissions(ctx context.Context, id uuid.UUID, perms []string) (model.Member, error)
	// Remove deletes the membership. The user row stays: their conversations hang off it.
	Remove(ctx context.Context, id uuid.UUID) error
	// Resend renews a pending invitation's expiry and queues the email again.
	Resend(ctx context.Context, id uuid.UUID, locale string) (model.Member, error)
}

// MemberServiceParams groups the collaborators of NewMemberService. NewRepo is repository.NewMemberRepo and Now is
// time.Now in production.
type MemberServiceParams struct {
	DB         postgres.DBTX
	Tx         TxRunner
	NewRepo    func(postgres.DBTX) repository.MemberRepo
	Users      UserFinder
	Principals PrincipalReader
	Audit      AuditWriter
	Enqueue    OutboxEnqueuer
	// MailEnabled is mailer.Enabled for the configured provider; without it invites are stored as not_configured.
	MailEnabled bool
	Members     config.MembersConfig
	Now         func() time.Time
}

type memberService struct{ MemberServiceParams }

func NewMemberService(params MemberServiceParams) MemberService {
	return &memberService{params}
}

// begin checks the request is for an org and loads the acting principal, who must hold code.
func (s *memberService) begin(ctx context.Context, code permission.Code) (model.Principal, error) {
	id, err := tenant.ID(ctx)
	if err != nil {
		return model.Principal{}, err
	}
	if id == tenant.PlatformID {
		return model.Principal{}, errors.ErrMemberNotFound
	}
	principal, err := s.Principals.Principal(ctx)
	if err != nil {
		return model.Principal{}, err
	}
	return principal, requirePermission(principal, code)
}

func (s *memberService) List(ctx context.Context, q string, params pagination.Params) (pagination.Page[model.Member], error) {
	if _, err := s.begin(ctx, permission.MembersRead); err != nil {
		return pagination.Page[model.Member]{}, err
	}
	rows, err := s.NewRepo(s.DB).List(ctx, q, params)
	if err != nil {
		return pagination.Page[model.Member]{}, errors.Normalize(err)
	}
	return pagination.Trim(rows, params, func(m model.Member) string { return pagination.Encode(m.Email, m.ID.String()) }), nil
}

func (s *memberService) Invite(ctx context.Context, rawEmail string, rawPerms []string, locale string) (model.Member, error) {
	principal, err := s.begin(ctx, permission.MembersCreate)
	if err != nil {
		return model.Member{}, err
	}
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return model.Member{}, err
	}
	perms, err := permission.Normalize(rawPerms)
	if err != nil {
		return model.Member{}, err
	}
	if err := mayGrant(principal, perms); err != nil {
		return model.Member{}, err
	}
	if err := s.refuseAdminEmail(ctx, email); err != nil {
		return model.Member{}, err
	}
	locale = model.NormalizeLocale(locale)
	now := s.Now()
	var created model.Member
	err = s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		member, err := s.NewRepo(tx).Insert(ctx, model.Member{
			Email: email, Permissions: perms, InvitedBy: principal.UserID, InvitedAt: now,
			InviteExpiresAt: now.Add(s.Members.InviteTTL), EmailStatus: s.initialEmailStatus(),
		})
		if err != nil {
			return err
		}
		created = member
		if err := s.queueEmail(ctx, tx, member, locale); err != nil {
			return err
		}
		return s.record(ctx, tx, principal, auditActionInvite, member.ID, map[string]any{
			auditMetaEmail: email, auditMetaPermissions: perms.Strings(), auditMetaEmailStatus: member.EmailStatus,
		})
	})
	return created, err
}

func (s *memberService) UpdatePermissions(ctx context.Context, id uuid.UUID, rawPerms []string) (model.Member, error) {
	principal, err := s.begin(ctx, permission.MembersUpdate)
	if err != nil {
		return model.Member{}, err
	}
	perms, err := permission.Normalize(rawPerms)
	if err != nil {
		return model.Member{}, err
	}
	var updated model.Member
	err = s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		repo := s.NewRepo(tx)
		target, err := repo.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := mayManage(principal, target); err != nil {
			return err
		}
		if err := mayGrant(principal, perms); err != nil {
			return err
		}
		if updated, err = repo.UpdatePermissions(ctx, id, perms.Strings()); err != nil {
			return err
		}
		return s.record(ctx, tx, principal, auditActionUpdate, id, map[string]any{
			auditMetaPermissions: perms.Strings(), auditMetaPreviousPermissions: target.Permissions.Strings(),
		})
	})
	return updated, err
}

func (s *memberService) Remove(ctx context.Context, id uuid.UUID) error {
	principal, err := s.begin(ctx, permission.MembersDelete)
	if err != nil {
		return err
	}
	return s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		repo := s.NewRepo(tx)
		target, err := repo.Get(ctx, id)
		if err != nil {
			return err
		}
		if target.UserID != nil {
			// The user is locked before the member row so that activation and removal take locks in one order.
			if err := repo.LockUser(ctx, *target.UserID); err != nil {
				return err
			}
		}
		if target, err = repo.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if err := mayManage(principal, target); err != nil {
			return err
		}
		if err := repo.Delete(ctx, id); err != nil {
			return err
		}
		revoked, err := s.revokeIfLast(ctx, repo, target)
		if err != nil {
			return err
		}
		return s.record(ctx, tx, principal, auditActionRemove, id, map[string]any{
			auditMetaEmail: target.Email, auditMetaPermissions: target.Permissions.Strings(), auditMetaSessionsRevoked: revoked,
		})
	})
}

// revokeIfLast ends the sessions of a user whose last membership just went and frees their Google binding, so a
// re-invite binds whichever Google account signs in next. It never deletes the users row: conversations.user_id
// cascades from it, and deleting it would erase the org's history.
func (s *memberService) revokeIfLast(ctx context.Context, repo repository.MemberRepo, removed model.Member) (bool, error) {
	if removed.UserID == nil {
		return false, nil
	}
	remaining, err := repo.CountMembershipsAcrossTenants(ctx, *removed.UserID)
	if err != nil || remaining > 0 {
		return false, err
	}
	if _, err := repo.DeleteUserSessions(ctx, *removed.UserID); err != nil {
		return false, err
	}
	return true, repo.ClearUserGoogleSub(ctx, *removed.UserID)
}

func (s *memberService) Resend(ctx context.Context, id uuid.UUID, locale string) (model.Member, error) {
	principal, err := s.begin(ctx, permission.MembersCreate)
	if err != nil {
		return model.Member{}, err
	}
	locale = model.NormalizeLocale(locale)
	var renewed model.Member
	err = s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		repo := s.NewRepo(tx)
		target, err := repo.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if target.Status == model.StatusActive {
			// A member who already signed in has nothing to be invited to.
			return errors.ErrMemberAlreadyExists
		}
		if err := mayManage(principal, target); err != nil {
			return err
		}
		if renewed, err = repo.RenewInvite(ctx, id, s.Now().Add(s.Members.InviteTTL), s.initialEmailStatus()); err != nil {
			return err
		}
		if err := s.queueEmail(ctx, tx, renewed, locale); err != nil {
			return err
		}
		return s.record(ctx, tx, principal, auditActionResend, id, map[string]any{auditMetaEmail: renewed.Email, auditMetaEmailStatus: renewed.EmailStatus})
	})
	return renewed, err
}

// initialEmailStatus is "pending" when a mailer can deliver and "not_configured" when the owner has to copy the link.
func (s *memberService) initialEmailStatus() string {
	if s.MailEnabled {
		return model.EmailPending
	}
	return model.EmailNotConfigured
}

// queueEmail stores the invitation email job beside the member row, so a committed invite always has its job. With no
// mailer configured nothing is queued.
func (s *memberService) queueEmail(ctx context.Context, tx pgx.Tx, member model.Member, locale string) error {
	if !s.MailEnabled {
		return nil
	}
	_, err := s.Enqueue(ctx, tx, model.StreamInviteEmail, model.InviteEmailPayload{MemberID: member.ID.String(), Locale: locale})
	return err
}

func (s *memberService) record(ctx context.Context, tx pgx.Tx, principal model.Principal, action string, memberID uuid.UUID, metadata map[string]any) error {
	return s.Audit.Record(ctx, tx, audit.Event{
		Actor: audit.ActorOwner, Action: action, TargetType: model.AuditTargetMember, TargetID: memberID.String(), Metadata: metadata,
	})
}

// refuseAdminEmail keeps the platform admin out of the member table: they sign in with a password and bypass
// permissions, so a member row for them would only confuse.
func (s *memberService) refuseAdminEmail(ctx context.Context, email string) error {
	user, _, err := s.Users.FindUserByEmail(tenant.WithID(ctx, tenant.PlatformID), email)
	if stderrors.Is(err, errors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return errors.Normalize(err)
	}
	if user.IsPlatformAdmin() {
		return errors.ErrMemberIsPlatformAdmin
	}
	return nil
}

// normalizeEmail lower-cases and trims, then accepts only a bare address: no display name, no angle brackets.
func normalizeEmail(raw string) (string, error) {
	email := authmodel.NormalizeEmail(raw)
	if email == "" {
		return "", errors.FieldError(fieldEmail, errors.FieldCodeRequired)
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > maxEmailLength {
		return "", errors.FieldError(fieldEmail, errors.FieldCodeInvalid)
	}
	return email, nil
}
