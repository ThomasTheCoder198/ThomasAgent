// Package convaccess answers one question for every service that touches a conversation: may the acting principal use a
// permission code beyond owning the row. The services keep their own ownership checks; this only widens a read or a
// delete to other people's rows when the org's permissions say so. The chat service reuses it for the member-only
// rules of B6 (no model choice, no money without usage.read), because it needs the same "which principal is this" answer.
package convaccess

import (
	"context"

	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
)

// PrincipalReader is what each consuming service declares for itself (rule 2); membermiddleware.ContextPrincipalReader
// satisfies it. It is repeated here only so the helpers below can take any of those declarations.
type PrincipalReader interface {
	Principal(ctx context.Context) (membermodel.Principal, error)
}

// principalOf returns the request's principal. A widget visitor, an MCP key, a nil reader and a context without a
// principal (a worker, a test) have none, so they never gain anything beyond their own rows.
func principalOf(ctx context.Context, principals PrincipalReader) (membermodel.Principal, bool) {
	if principals == nil {
		return membermodel.Principal{}, false
	}
	if _, visitor := visitorctx.From(ctx); visitor {
		return membermodel.Principal{}, false
	}
	if _, key := mcpcaller.From(ctx); key {
		return membermodel.Principal{}, false
	}
	principal, err := principals.Principal(ctx)
	return principal, err == nil
}

// Holds reports whether the request's principal holds code. No principal holds nothing.
func Holds(ctx context.Context, principals PrincipalReader, code permission.Code) bool {
	principal, ok := principalOf(ctx, principals)
	return ok && principal.Can(code)
}

// IsMember reports whether the request's principal is an org member, not the platform admin. No principal is not a
// member: a worker, a widget visitor and an MCP key have their own rules.
func IsMember(ctx context.Context, principals PrincipalReader) bool {
	principal, ok := principalOf(ctx, principals)
	return ok && !principal.IsPlatformAdmin()
}

// Lacks reports whether a principal is present and does not hold code. With no principal it is false: such a caller is
// not an app session, and the route label already refused anyone who should not be here.
func Lacks(ctx context.Context, principals PrincipalReader, code permission.Code) bool {
	principal, ok := principalOf(ctx, principals)
	return ok && !principal.Can(code)
}
