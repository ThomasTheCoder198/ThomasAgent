package service

import (
	"context"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// PrincipalReader loads the acting user's principal for the org in ctx. It is declared here, by its consumer (rule 2);
// the container wires the reader that returns the principal RequireMember loaded for the request. The service still
// checks its own members.* codes, a second line of defence behind the route labels.
type PrincipalReader interface {
	Principal(ctx context.Context) (model.Principal, error)
}

// covers reports whether the principal may hand out, or manage a holder of, exactly the set (delegation, spec §5.4).
func covers(p model.Principal, set permission.Set) bool {
	return p.IsPlatformAdmin() || p.Permissions.Covers(set)
}

// requirePermission refuses a principal that lacks code. The route labels say the same; keeping the check here means the
// service stays safe for any caller.
func requirePermission(p model.Principal, code permission.Code) error {
	if !p.Can(code) {
		return errors.ErrForbidden
	}
	return nil
}

// mayGrant is the first delegation rule: only permissions the actor holds can be given.
func mayGrant(p model.Principal, set permission.Set) error {
	if !covers(p, set) {
		return errors.ErrForbidden
	}
	return nil
}

// mayManage is the second and third delegation rules: a member edits or removes only a holder of a subset of their own
// permissions, and never themself. The admin is bound by none of them.
func mayManage(p model.Principal, target model.Member) error {
	if p.IsPlatformAdmin() {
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
