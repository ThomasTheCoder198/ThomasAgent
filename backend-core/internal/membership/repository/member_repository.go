package repository

import (
	"context"
	stderrors "errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/orgsql"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// memberColumns reads a member with the display name of the user it is bound to (empty while the invite is pending).
const memberColumns = `m.id, m.tenant_id, m.email, m.user_id, COALESCE(u.display_name, ''), m.permissions, m.status, m.invited_by,
	m.invited_at, m.invite_expires_at, m.joined_at, m.email_status, m.email_sent_at`

// memberSelect is the read of one or more members; callers append the WHERE clause.
const memberSelect = `SELECT ` + memberColumns + ` FROM org_members m LEFT JOIN users u ON u.id = m.user_id`

// returningMember reads the row a write just produced (CTE "m") together with its user's display name.
const returningMember = ` SELECT ` + memberColumns + ` FROM m LEFT JOIN users u ON u.id = m.user_id`

// liveOrgs limits a cross-tenant read to orgs that are not soft-deleted or being purged; a restore brings the rest back.
const liveOrgs = `JOIN organizations o ON o.id = m.tenant_id AND ` + orgsql.Live

// MemberRepo stores org members. The org-scoped methods filter by the tenant in ctx (the org); the AcrossTenants
// methods are the named system entry points that sign-in and the membership check use, filtered only by the
// authenticated identity (rule 11).
type MemberRepo interface {
	// List reads up to params.Fetch() members after the cursor by (email, id); q matches the email or the display name.
	List(ctx context.Context, q string, params pagination.Params) ([]model.Member, error)
	Get(ctx context.Context, id uuid.UUID) (model.Member, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (model.Member, error)
	// Insert answers MEMBER_ALREADY_EXISTS for an email already in the org.
	Insert(ctx context.Context, m model.Member) (model.Member, error)
	UpdatePermissions(ctx context.Context, id uuid.UUID, permissions []string) (model.Member, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// SetEmailStatus records the outcome of the invitation email job; sentAt is nil unless the mail was sent.
	SetEmailStatus(ctx context.Context, id uuid.UUID, status string, sentAt *time.Time) error
	// InviteMailContext reads the org name and the inviter's display name for the invitation email. A member whose
	// org is soft-deleted reads as MEMBER_NOT_FOUND: there is nothing to invite to.
	InviteMailContext(ctx context.Context, id uuid.UUID) (model.InviteMailContext, error)
	// RenewInvite gives the invitation a new expiry and resets the email state for another send.
	RenewInvite(ctx context.Context, id uuid.UUID, expiresAt time.Time, emailStatus string) (model.Member, error)

	// FindMembershipsAcrossTenants returns the user's active memberships in live orgs, first by org name.
	FindMembershipsAcrossTenants(ctx context.Context, userID uuid.UUID) ([]model.Member, error)
	// FindActiveMembershipAcrossTenants is the per-request membership check: one row by (org, user), active, in a live
	// org. ok is false for a non-member, a pending invite or an org that is gone; the caller answers all three alike.
	FindActiveMembershipAcrossTenants(ctx context.Context, orgID string, userID uuid.UUID) (member model.Member, ok bool, err error)
	// FindInvitesAcrossTenants returns the pending invitations of an email in live orgs, expired ones included
	// (the caller filters with EffectiveStatus), first by org name.
	FindInvitesAcrossTenants(ctx context.Context, email string) ([]model.Member, error)
	// ActivateInvitesAcrossTenants binds every unexpired invitation of the email in a live org to the user.
	ActivateInvitesAcrossTenants(ctx context.Context, email string, userID uuid.UUID, now time.Time) (int, error)
	// CountMembershipsAcrossTenants counts every membership row of the user, soft-deleted orgs included: a restored
	// org gives its members back, so those rows still count as access.
	CountMembershipsAcrossTenants(ctx context.Context, userID uuid.UUID) (int, error)

	// LockUser serializes removals and activations of one user, so two removals cannot each see the other's row and
	// both skip the revocation of the last membership.
	LockUser(ctx context.Context, userID uuid.UUID) error
	// DeleteUserSessions and ClearUserGoogleSub act on platform-tenant rows owned by auth. They run when the user's
	// last membership goes: the sessions die, and the next Google account that signs in with the re-invited email binds.
	DeleteUserSessions(ctx context.Context, userID uuid.UUID) (int64, error)
	ClearUserGoogleSub(ctx context.Context, userID uuid.UUID) error
}

type memberRepo struct {
	db postgres.DBTX
}

// NewMemberRepo works on a pool or on a transaction.
func NewMemberRepo(db postgres.DBTX) MemberRepo {
	return &memberRepo{db: db}
}

func scanMember(row pgx.Row) (model.Member, error) {
	var m model.Member
	var codes []string
	err := row.Scan(&m.ID, &m.OrgID, &m.Email, &m.UserID, &m.DisplayName, &codes, &m.Status, &m.InvitedBy,
		&m.InvitedAt, &m.InviteExpiresAt, &m.JoinedAt, &m.EmailStatus, &m.EmailSentAt)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.Member{}, errors.ErrMemberNotFound
	}
	if err != nil {
		return model.Member{}, fmt.Errorf("scan member: %w", err)
	}
	m.Permissions = make(permission.Set, len(codes))
	for _, code := range codes {
		m.Permissions[permission.Code(code)] = struct{}{}
	}
	return m, nil
}

func (r *memberRepo) collect(rows pgx.Rows, op string) ([]model.Member, error) {
	defer rows.Close()
	members := []model.Member{}
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return members, nil
}

func (r *memberRepo) List(ctx context.Context, q string, params pagination.Params) ([]model.Member, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return nil, err
	}
	var afterEmail, afterID *string
	if params.Cursor != "" {
		pos, err := pagination.Decode(params.Cursor)
		if err != nil {
			return nil, err
		}
		afterEmail, afterID = &pos.Key, &pos.ID
	}
	rows, err := r.db.Query(ctx, memberSelect+` WHERE m.tenant_id = $1
		AND ($2::text IS NULL OR (m.email, m.id::text) > ($2, $3::text))
		AND ($4::text IS NULL OR m.email ILIKE $4 OR u.display_name ILIKE $4)
		ORDER BY m.email, m.id LIMIT $5`, tenantID, afterEmail, afterID, pagination.SearchPattern(q), params.Fetch())
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return r.collect(rows, "list members")
}

func (r *memberRepo) Get(ctx context.Context, id uuid.UUID) (model.Member, error) {
	return r.get(ctx, id, "")
}

func (r *memberRepo) GetForUpdate(ctx context.Context, id uuid.UUID) (model.Member, error) {
	return r.get(ctx, id, " FOR UPDATE OF m")
}

func (r *memberRepo) get(ctx context.Context, id uuid.UUID, lock string) (model.Member, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Member{}, err
	}
	return scanMember(r.db.QueryRow(ctx, memberSelect+` WHERE m.id = $1 AND m.tenant_id = $2`+lock, id, tenantID))
}

func (r *memberRepo) Insert(ctx context.Context, m model.Member) (model.Member, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Member{}, err
	}
	created, err := scanMember(r.db.QueryRow(ctx, `WITH m AS (
		INSERT INTO org_members (tenant_id, email, permissions, status, invited_by, invited_at, invite_expires_at, email_status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING *)`+returningMember, tenantID, m.Email, m.Permissions.Strings(),
		model.StatusInvited, m.InvitedBy, m.InvitedAt, m.InviteExpiresAt, m.EmailStatus))
	if postgres.IsUniqueViolation(err) {
		return model.Member{}, errors.ErrMemberAlreadyExists
	}
	return created, err
}

func (r *memberRepo) UpdatePermissions(ctx context.Context, id uuid.UUID, permissions []string) (model.Member, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Member{}, err
	}
	return scanMember(r.db.QueryRow(ctx, `WITH m AS (UPDATE org_members SET permissions = $3 WHERE id = $1 AND tenant_id = $2 RETURNING *)`+
		returningMember, id, tenantID, permissions))
}

func (r *memberRepo) Delete(ctx context.Context, id uuid.UUID) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `DELETE FROM org_members WHERE id = $1 AND tenant_id = $2`, id, tenantID)
	if err != nil {
		return fmt.Errorf("delete member: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrMemberNotFound
	}
	return nil
}

func (r *memberRepo) SetEmailStatus(ctx context.Context, id uuid.UUID, status string, sentAt *time.Time) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	tag, err := r.db.Exec(ctx, `UPDATE org_members SET email_status = $3, email_sent_at = $4 WHERE id = $1 AND tenant_id = $2`, id, tenantID, status, sentAt)
	if err != nil {
		return fmt.Errorf("set member email status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errors.ErrMemberNotFound
	}
	return nil
}

func (r *memberRepo) InviteMailContext(ctx context.Context, id uuid.UUID) (model.InviteMailContext, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.InviteMailContext{}, err
	}
	var mailContext model.InviteMailContext
	err = r.db.QueryRow(ctx, `SELECT o.name, COALESCE(u.display_name, '') FROM org_members m
		JOIN organizations o ON o.id = m.tenant_id AND o.deleted_at IS NULL
		LEFT JOIN users u ON u.id = m.invited_by
		WHERE m.id = $1 AND m.tenant_id = $2`, id, tenantID).Scan(&mailContext.OrgName, &mailContext.InviterName)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return model.InviteMailContext{}, errors.ErrMemberNotFound
	}
	if err != nil {
		return model.InviteMailContext{}, fmt.Errorf("read invite mail context: %w", err)
	}
	return mailContext, nil
}

func (r *memberRepo) RenewInvite(ctx context.Context, id uuid.UUID, expiresAt time.Time, emailStatus string) (model.Member, error) {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return model.Member{}, err
	}
	return scanMember(r.db.QueryRow(ctx, `WITH m AS (UPDATE org_members SET invite_expires_at = $3, email_status = $4, email_sent_at = NULL
		WHERE id = $1 AND tenant_id = $2 RETURNING *)`+returningMember, id, tenantID, expiresAt, emailStatus))
}

func (r *memberRepo) FindMembershipsAcrossTenants(ctx context.Context, userID uuid.UUID) ([]model.Member, error) {
	rows, err := r.db.Query(ctx, memberSelect+` `+liveOrgs+` WHERE m.user_id = $1 AND m.status = $2 ORDER BY lower(o.name), o.id`, userID, model.StatusActive)
	if err != nil {
		return nil, fmt.Errorf("find memberships: %w", err)
	}
	return r.collect(rows, "find memberships")
}

func (r *memberRepo) FindActiveMembershipAcrossTenants(ctx context.Context, orgID string, userID uuid.UUID) (model.Member, bool, error) {
	member, err := scanMember(r.db.QueryRow(ctx, memberSelect+` `+liveOrgs+` WHERE m.tenant_id = $1 AND m.user_id = $2 AND m.status = $3`, orgID, userID, model.StatusActive))
	if stderrors.Is(err, errors.ErrMemberNotFound) {
		return model.Member{}, false, nil
	}
	if err != nil {
		return model.Member{}, false, fmt.Errorf("find active membership: %w", err)
	}
	return member, true, nil
}

func (r *memberRepo) FindInvitesAcrossTenants(ctx context.Context, email string) ([]model.Member, error) {
	rows, err := r.db.Query(ctx, memberSelect+` `+liveOrgs+` WHERE m.email = $1 AND m.status = $2 ORDER BY lower(o.name), o.id`, email, model.StatusInvited)
	if err != nil {
		return nil, fmt.Errorf("find invites: %w", err)
	}
	return r.collect(rows, "find invites")
}

func (r *memberRepo) ActivateInvitesAcrossTenants(ctx context.Context, email string, userID uuid.UUID, now time.Time) (int, error) {
	tag, err := r.db.Exec(ctx, `UPDATE org_members SET user_id = $2, status = $4, joined_at = $3
		WHERE email = $1 AND status = $5 AND invite_expires_at > $3
		AND tenant_id IN (SELECT o.id FROM organizations o WHERE `+orgsql.Live+`)`,
		email, userID, now, model.StatusActive, model.StatusInvited)
	if err != nil {
		return 0, fmt.Errorf("activate invites: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func (r *memberRepo) CountMembershipsAcrossTenants(ctx context.Context, userID uuid.UUID) (int, error) {
	var count int
	if err := r.db.QueryRow(ctx, `SELECT count(*) FROM org_members WHERE user_id = $1`, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count memberships: %w", err)
	}
	return count, nil
}

func (r *memberRepo) LockUser(ctx context.Context, userID uuid.UUID) error {
	if _, err := r.db.Exec(ctx, `SELECT 1 FROM users WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, userID, tenant.PlatformID); err != nil {
		return fmt.Errorf("lock user: %w", err)
	}
	return nil
}

func (r *memberRepo) DeleteUserSessions(ctx context.Context, userID uuid.UUID) (int64, error) {
	tag, err := r.db.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1 AND tenant_id = $2`, userID, tenant.PlatformID)
	if err != nil {
		return 0, fmt.Errorf("delete user sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func (r *memberRepo) ClearUserGoogleSub(ctx context.Context, userID uuid.UUID) error {
	if _, err := r.db.Exec(ctx, `UPDATE users SET google_sub = NULL WHERE id = $1 AND tenant_id = $2`, userID, tenant.PlatformID); err != nil {
		return fmt.Errorf("clear google sub: %w", err)
	}
	return nil
}
