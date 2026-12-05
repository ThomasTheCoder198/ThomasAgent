package middleware

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

type labelKind string

// The five labels of spec §6.1 plus AppProxy, whose per-path permission is resolved in the proxy service (RBAC B4).
const (
	kindPerm          labelKind = "perm"
	kindAnyOf         labelKind = "anyOf"
	kindOwnerOr       labelKind = "ownerOr"
	kindPlatformAdmin labelKind = "platformAdmin"
	kindAuthenticated labelKind = "authenticated"
	kindAppProxy      labelKind = "appProxy"
	// kindOrgQuery is a platform route that also serves one org's own members: the org comes from a query parameter, not
	// the path (RBAC B6, the /usage routes).
	kindOrgQuery labelKind = "orgQuery"
)

// Log keys of a refused route.
const (
	logPermission = "permission"
	logRoute      = "route"
	logMethod     = "method"
	logLabel      = "label"
	logPathPrefix = "path_prefix"
	logUserID     = "user_id"
)

// Label says what a route needs. The zero Label grants nothing.
type Label struct {
	kind  labelKind
	codes []permission.Code
	// pathParam and resolve belong to AppProxy only: the permission depends on the proxied path.
	pathParam string
	resolve   PathResolver
	// queryParam and members belong to OrgQuery only.
	queryParam string
	members    MembershipLookup
}

// PathResolver maps a proxied call to the label it needs and to the path prefix to log (never the full path, which
// carries ids). The unknown case must return PlatformAdmin, never the zero Label.
type PathResolver func(method, path string) (Label, string)

// Perm needs one permission of the path org.
func Perm(c permission.Code) Label { return Label{kind: kindPerm, codes: []permission.Code{c}} }

// AnyOf needs at least one of the permissions.
func AnyOf(codes ...permission.Code) Label {
	return Label{kind: kindAnyOf, codes: append([]permission.Code(nil), codes...)}
}

// OwnerOr passes any member with chat.use or c; the service then decides whether the data is the caller's own, or c
// lets them read someone else's (spec §6.2).
func OwnerOr(c permission.Code) Label { return Label{kind: kindOwnerOr, codes: []permission.Code{c}} }

// PlatformAdmin passes only the platform admin.
func PlatformAdmin() Label { return Label{kind: kindPlatformAdmin} }

// Authenticated passes any signed-in user; the fixed list of such routes is in the middleware README.
func Authenticated() Label { return Label{kind: kindAuthenticated} }

// AppProxy marks the generic app route. Enforce asks resolve for the label of the path in the route parameter
// pathParam at request time and applies it like any other label (RBAC B4, spec §6.3). On its own the label allows
// only the admin, so a caller that skips the resolution still opens nothing.
func AppProxy(pathParam string, resolve PathResolver) Label {
	return Label{kind: kindAppProxy, pathParam: pathParam, resolve: resolve}
}

// OrgQuery labels a platform route that a member may also call for their own org (spec §6.4). The admin passes as on
// PlatformAdmin. A member must name the org in the query parameter queryParam: with none the route stays admin-only
// (FORBIDDEN); an org they do not belong to is NOT_FOUND, the answer RequireMember gives; a member without code in that
// org is FORBIDDEN. members is the same lookup RequireMember uses, so a permission change applies on the next request.
func OrgQuery(queryParam string, code permission.Code, members MembershipLookup) Label {
	return Label{kind: kindOrgQuery, codes: []permission.Code{code}, queryParam: queryParam, members: members}
}

// Codes returns the permission codes the label names.
func (l Label) Codes() []permission.Code { return append([]permission.Code(nil), l.codes...) }

// String is the label as the README table shows it: "perm(agents.read)", "platformAdmin", …
func (l Label) String() string {
	if len(l.codes) == 0 {
		return string(l.kind)
	}
	parts := make([]string, len(l.codes))
	for i, code := range l.codes {
		parts[i] = string(code)
	}
	return fmt.Sprintf("%s(%s)", l.kind, strings.Join(parts, ","))
}

func (l Label) valid() bool {
	switch l.kind {
	case kindPerm, kindOwnerOr:
		return len(l.codes) == 1 && isKnownCode(l.codes[0])
	case kindAnyOf:
		return len(l.codes) > 0 && allKnown(l.codes)
	case kindAppProxy, kindOrgQuery:
		return l.validParameterized()
	case kindPlatformAdmin, kindAuthenticated:
		return len(l.codes) == 0
	default:
		return false
	}
}

// validParameterized checks the two labels that carry a parameter beside their codes: AppProxy a path parameter and a
// resolver, OrgQuery one known code and a query parameter. A missing members lookup is not invalid: enforce fails closed.
func (l Label) validParameterized() bool {
	if l.kind == kindAppProxy {
		return len(l.codes) == 0 && l.pathParam != "" && l.resolve != nil
	}
	return len(l.codes) == 1 && isKnownCode(l.codes[0]) && l.queryParam != ""
}

func allKnown(codes []permission.Code) bool {
	for _, code := range codes {
		if !isKnownCode(code) {
			return false
		}
	}
	return true
}

func isKnownCode(code permission.Code) bool {
	for _, known := range permission.All {
		if known == code {
			return true
		}
	}
	return false
}

// allows is the whole decision; the admin is bound by no permission label.
func (l Label) allows(p model.Principal) bool {
	switch l.kind {
	case kindPerm:
		return p.Can(l.codes[0])
	case kindAnyOf:
		return p.CanAny(l.codes...)
	case kindOwnerOr:
		return p.CanAny(permission.ChatUse, l.codes[0])
	case kindAuthenticated:
		return true
	case kindPlatformAdmin, kindAppProxy, kindOrgQuery:
		// OrgQuery's member path is decided in enforce, which has the request; on its own the label opens only the admin.
		return p.IsPlatformAdmin()
	default:
		return false
	}
}

// LabelRegistry records the label of every route registered through Register, keyed by method and full path. It is
// filled while the routes are wired and only read afterwards, so it needs no lock.
type LabelRegistry struct {
	labels map[string]Label
	log    *slog.Logger
}

// NewLabelRegistry creates an empty registry; log may be nil (tests).
func NewLabelRegistry(log *slog.Logger) *LabelRegistry {
	return &LabelRegistry{labels: map[string]Label{}, log: log}
}

func routeKey(method, fullPath string) string { return method + " " + fullPath }

// Register mounts a handler behind Enforce(label) and records the label. An invalid label or a duplicate route is a
// wiring bug, so it panics at startup instead of leaving a route unguarded.
func (r *LabelRegistry) Register(g *gin.RouterGroup, method, path string, label Label, handlers ...gin.HandlerFunc) {
	if !label.valid() {
		panic(fmt.Sprintf("route %s %s has an invalid label %q", method, path, label))
	}
	full := strings.TrimSuffix(g.BasePath(), "/") + path
	key := routeKey(method, full)
	if _, dup := r.labels[key]; dup {
		panic("route registered twice: " + key)
	}
	r.labels[key] = label
	chain := append([]gin.HandlerFunc{enforce(label, r.log)}, handlers...)
	g.Handle(method, path, chain...)
}

// Lookup returns the label of a route by the method and the full gin path of the matched route.
func (r *LabelRegistry) Lookup(method, fullPath string) (Label, bool) {
	label, ok := r.labels[routeKey(method, fullPath)]
	return label, ok
}

// Remove forgets a route's label. It exists for the tests that prove an unlabeled route is denied at runtime.
func (r *LabelRegistry) Remove(method, fullPath string) { delete(r.labels, routeKey(method, fullPath)) }

// Entries lists "METHOD path" keys with their labels, sorted, for the README table and the tests.
func (r *LabelRegistry) Entries() []string {
	out := make([]string, 0, len(r.labels))
	for key, label := range r.labels {
		out = append(out, key+" "+label.String())
	}
	sort.Strings(out)
	return out
}

// Enforce refuses a principal the label does not allow with FORBIDDEN. It runs after RequireOrg. Register attaches it
// itself, so a handler is never wired by hand.
func Enforce(label Label) gin.HandlerFunc { return enforce(label, nil) }

func enforce(label Label, log *slog.Logger) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		p, ok := principalOrUser(ctx.Request.Context())
		if !ok {
			httpx.Fail(ctx, errors.ErrUnauthenticated)
			return
		}
		effective, prefix := label, ""
		if label.kind == kindOrgQuery && !p.IsPlatformAdmin() {
			scoped, err := orgQueryPrincipal(ctx, label)
			if err != nil {
				logRefusal(ctx, log, p, effective, prefix, err)
				httpx.Fail(ctx, err)
				return
			}
			ctx.Request = ctx.Request.WithContext(WithPrincipal(ctx.Request.Context(), scoped))
			ctx.Next()
			return
		}
		if label.kind == kindAppProxy {
			effective, prefix = label.resolve(ctx.Request.Method, ctx.Param(label.pathParam))
		}
		if !effective.allows(p) {
			logRefusal(ctx, log, p, effective, prefix, errors.ErrForbidden)
			httpx.Fail(ctx, errors.ErrForbidden)
			return
		}
		ctx.Next()
	}
}

// logRefusal logs a refused route once, at WARN. The label names the missing permission; the user id finds the member,
// and no email is logged.
func logRefusal(ctx *gin.Context, log *slog.Logger, p model.Principal, label Label, prefix string, refusal error) {
	if log == nil {
		return
	}
	log.WarnContext(ctx.Request.Context(), "permission denied", slog.String(logUserID, p.UserID.String()),
		slog.String(logging.FieldErrorCode, string(errors.CodeOf(refusal))), slog.String(logMethod, ctx.Request.Method), slog.String(logRoute, httpx.RoutePattern(ctx)),
		slog.String(logLabel, label.String()), slog.String(logPathPrefix, prefix))
}

// orgQueryPrincipal is the member side of OrgQuery: the org named in the query, loaded as RequireMember loads a path
// org, then the label's permission in it. Every refusal is decided here, before any handler runs.
func orgQueryPrincipal(ctx *gin.Context, label Label) (model.Principal, error) {
	orgID := ctx.Query(label.queryParam)
	if orgID == "" || label.members == nil {
		// No lookup is a wiring gap (only a route test builds routes without one): fail closed, to admin only.
		return model.Principal{}, errors.ErrForbidden
	}
	user, ok := authmiddleware.UserFromContext(ctx.Request.Context())
	if !ok {
		return model.Principal{}, errors.ErrUnauthenticated
	}
	principal, err := loadPrincipal(ctx.Request.Context(), label.members, user, orgID)
	if err != nil {
		return model.Principal{}, err
	}
	if !principal.Can(label.codes[0]) {
		return model.Principal{}, errors.ErrForbidden
	}
	return principal, nil
}

// DenyUnlabeled is group-level middleware on every group derived from RequireSession. A route the registry does not
// know answers FORBIDDEN, so a route added without a label is refused at runtime and does not depend on the route
// test to be caught.
func DenyUnlabeled(reg *LabelRegistry) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if _, ok := reg.Lookup(ctx.Request.Method, ctx.FullPath()); !ok {
			if reg.log != nil {
				reg.log.WarnContext(ctx.Request.Context(), "route has no permission label",
					slog.String(logMethod, ctx.Request.Method), slog.String(logRoute, httpx.RoutePattern(ctx)))
			}
			httpx.Fail(ctx, errors.ErrForbidden)
			return
		}
		ctx.Next()
	}
}
