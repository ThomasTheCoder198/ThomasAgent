// Package middleware holds the request-time authorization of RBAC: the principal, the route labels and the checks
// that make every authenticated route refuse by default.
package middleware

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// MembershipLookup is satisfied by service.MembershipDirectory; the middleware declares only what it reads.
type MembershipLookup interface {
	// Find returns the user's active membership of one live org; ok is false when there is none.
	Find(ctx context.Context, orgID string, userID uuid.UUID) (model.Member, bool, error)
}

type principalKey struct{}

// PrincipalFromContext returns the principal RequireMember loaded for this request.
func PrincipalFromContext(ctx context.Context) (model.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(model.Principal)
	return p, ok
}

// WithPrincipal carries a principal into downstream work and tests.
func WithPrincipal(ctx context.Context, p model.Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// RequireMember runs after RequireSession and before RequireOrg on every route with an org in its path. It builds the
// principal from the session user: the platform admin passes with no lookup; a member needs an active membership of
// the path org, read from the database on every request so a permission change applies at once (plan D5). A
// non-member, a pending invitee and an unknown org all get NOT_FOUND, before RequireOrg can say anything about the
// org's state (spec §6.1), so one org's existence never leaks to another's members.
func RequireMember(members MembershipLookup) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
		if !ok {
			httpx.Fail(ctx, errors.ErrUnauthenticated)
			return
		}
		orgID := ctx.Param(orgmiddleware.PathParamOrgID)
		principal, err := loadPrincipal(ctx.Request.Context(), members, user, orgID)
		if err != nil {
			httpx.Fail(ctx, err)
			return
		}
		ctx.Request = ctx.Request.WithContext(WithPrincipal(ctx.Request.Context(), principal))
		ctx.Next()
	}
}

func loadPrincipal(ctx context.Context, members MembershipLookup, user authmodel.User, orgID string) (model.Principal, error) {
	switch user.Kind {
	case authmodel.KindPlatformAdmin:
		return model.Principal{UserID: user.ID, Kind: user.Kind, OrgID: orgID}, nil
	case authmodel.KindMember:
		member, found, err := members.Find(ctx, orgID, user.ID)
		if err != nil {
			return model.Principal{}, err
		}
		if !found {
			return model.Principal{}, errors.ErrNotFound
		}
		return model.Principal{UserID: user.ID, Kind: user.Kind, OrgID: orgID, Permissions: member.Permissions}, nil
	default:
		// A kind this code does not know holds nothing, instead of defaulting to either side.
		return model.Principal{}, errors.ErrForbidden
	}
}

// principalOrUser is the principal of a route with no org in its path: the admin keeps their kind, a member holds no
// org permission there, so only platform-wide labels (admin) and Authenticated can pass.
func principalOrUser(ctx context.Context) (model.Principal, bool) {
	if p, ok := PrincipalFromContext(ctx); ok {
		return p, true
	}
	user, ok := authmiddleware.UserFromContext(ctx)
	if !ok {
		return model.Principal{}, false
	}
	return model.Principal{UserID: user.ID, Kind: user.Kind}, true
}

// SeesMoney is the D12 rule for a controller: false only for a request whose principal lacks usage.read. The admin, a
// member holding it and a request with no principal (a worker, a test) see amounts.
func SeesMoney(ctx context.Context) bool {
	p, ok := PrincipalFromContext(ctx)
	return !ok || p.Can(permission.UsageRead)
}

// ContextPrincipalReader gives the membership service the principal the middleware loaded; the service stays safe
// for a caller that bypassed it, because no principal is UNAUTHENTICATED.
type ContextPrincipalReader struct{}

// Principal returns the request's principal, or UNAUTHENTICATED when none was loaded.
func (ContextPrincipalReader) Principal(ctx context.Context) (model.Principal, error) {
	if p, ok := PrincipalFromContext(ctx); ok {
		return p, nil
	}
	return model.Principal{}, errors.ErrUnauthenticated
}
