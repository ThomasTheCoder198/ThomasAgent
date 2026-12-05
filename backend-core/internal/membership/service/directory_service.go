package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// MembershipDirectory answers "which orgs is this signed-in user in" for the request principal, /auth/me and the
// member's org list. It reads across tenants, filtered only by the authenticated user id, never by a client value
// (rule 11), and is not org-scoped like MemberService.
type MembershipDirectory interface {
	// Find returns the user's active membership of one live org; ok is false when there is none.
	Find(ctx context.Context, orgID string, userID uuid.UUID) (model.Member, bool, error)
	// ListForUser returns every active membership in a live org, first by org name.
	ListForUser(ctx context.Context, userID uuid.UUID) ([]model.Member, error)
}

type membershipDirectory struct {
	db      postgres.DBTX
	newRepo func(postgres.DBTX) repository.MemberRepo
}

// NewMembershipDirectory reads through db (the pool).
func NewMembershipDirectory(db postgres.DBTX, newRepo func(postgres.DBTX) repository.MemberRepo) MembershipDirectory {
	return &membershipDirectory{db: db, newRepo: newRepo}
}

func (d *membershipDirectory) Find(ctx context.Context, orgID string, userID uuid.UUID) (model.Member, bool, error) {
	member, ok, err := d.newRepo(d.db).FindActiveMembershipAcrossTenants(ctx, orgID, userID)
	return member, ok, errors.Normalize(err)
}

func (d *membershipDirectory) ListForUser(ctx context.Context, userID uuid.UUID) ([]model.Member, error) {
	members, err := d.newRepo(d.db).FindMembershipsAcrossTenants(ctx, userID)
	return members, errors.Normalize(err)
}
