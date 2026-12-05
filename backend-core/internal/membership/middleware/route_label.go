package middleware

import (
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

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
	case kindAppProxy:
		return len(l.codes) == 0 && l.pathParam != "" && l.resolve != nil
	case kindPlatformAdmin, kindAuthenticated:
		return len(l.codes) == 0
	default:
		return false
	}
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
	case kindPlatformAdmin, kindAppProxy:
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
		if label.kind == kindAppProxy {
			effective, prefix = label.resolve(ctx.Request.Method, ctx.Param(label.pathParam))
		}
		if !effective.allows(p) {
			if log != nil {
				// The label names the missing permission; the user id finds the member, and no email is logged.
				log.WarnContext(ctx.Request.Context(), "permission denied", slog.String(logUserID, p.UserID.String()),
					slog.String(logging.FieldErrorCode, string(errors.CodeForbidden)), slog.String(logMethod, ctx.Request.Method), slog.String(logRoute, httpx.RoutePattern(ctx)),
					slog.String(logLabel, effective.String()), slog.String(logPathPrefix, prefix))
			}
			httpx.Fail(ctx, errors.ErrForbidden)
			return
		}
		ctx.Next()
	}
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
