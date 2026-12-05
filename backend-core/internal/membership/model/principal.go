package model

import (
	"github.com/google/uuid"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// Principal is the acting user in the org of the request: who they are, what kind of account, and what that org lets
// them do. It is loaded on every request, never cached across requests, so a permission change applies at once
// (plan RBAC D5). A platform admin carries no permission set; Can answers true for everything. OrgID is empty on the
// routes that name no org.
type Principal struct {
	UserID      uuid.UUID
	Kind        authmodel.Kind
	OrgID       string
	Permissions permission.Set
}

// IsPlatformAdmin reports whether the principal is the platform admin.
func (p Principal) IsPlatformAdmin() bool { return p.Kind == authmodel.KindPlatformAdmin }

// Can reports whether the principal holds code; the admin holds every code.
func (p Principal) Can(code permission.Code) bool {
	return p.IsPlatformAdmin() || p.Permissions.Has(code)
}

// CanAny reports whether the principal holds at least one of the codes.
func (p Principal) CanAny(codes ...permission.Code) bool {
	for _, code := range codes {
		if p.Can(code) {
			return true
		}
	}
	return false
}
