package service

import (
	"context"

	"github.com/google/uuid"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// Principal is the acting user in the org of the request: who they are, what kind of account, and what the org lets
// them do. A platform admin carries no permission set; Can answers true for everything.
type Principal struct {
	UserID      uuid.UUID
	Kind        authmodel.Kind
	Permissions permission.Set
}

// PrincipalReader loads the acting user's principal for the org in ctx. It is declared here, by its consumer (rule 2);
// the route-level principal of RBAC task B3 satisfies it, and until then the container wires an interim reader.
type PrincipalReader interface {
	Principal(ctx context.Context) (Principal, error)
}

// Can reports whether the principal holds code; the admin holds every code.
func (p Principal) Can(code permission.Code) bool {
	return p.Kind == authmodel.KindPlatformAdmin || p.Permissions.Has(code)
}

// covers reports whether the principal may hand out, or manage a holder of, exactly the set (delegation, spec §5.4).
func (p Principal) covers(set permission.Set) bool {
	return p.Kind == authmodel.KindPlatformAdmin || p.Permissions.Covers(set)
}

// require refuses a principal that lacks code. The route labels of B3 say the same; keeping the check here means the
// service stays safe for any caller.
func (p Principal) require(code permission.Code) error {
	if !p.Can(code) {
		return errors.ErrForbidden
	}
	return nil
}

// mayGrant is the first delegation rule: only permissions the actor holds can be given.
func (p Principal) mayGrant(set permission.Set) error {
	if !p.covers(set) {
		return errors.ErrForbidden
	}
	return nil
}

// mayManage is the second and third delegation rules: a member edits or removes only a holder of a subset of their own
// permissions, and never themself. The admin is bound by none of them.
func (p Principal) mayManage(target model.Member) error {
	if p.Kind == authmodel.KindPlatformAdmin {
		return nil
	}
	if target.UserID != nil && *target.UserID == p.UserID {
		return errors.ErrForbidden
	}
	if !p.Permissions.Covers(target.Permissions) {
		return errors.ErrForbidden
	}
	return nil
}
