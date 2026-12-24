package middleware

import (
	"context"
	stderrors "errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

type lookupStub struct {
	member model.Member
	found  bool
	err    error
	calls  int
}

func (l *lookupStub) Find(context.Context, string, uuid.UUID) (model.Member, bool, error) {
	l.calls++
	return l.member, l.found, l.err
}

func setOf(t *testing.T, codes ...string) permission.Set {
	t.Helper()
	set, err := permission.Normalize(codes)
	require.NoError(t, err)
	return set
}

// engineAs puts the session user (when given) in the request context, as RequireSession does.
func engineAs(user *authmodel.User) *gin.Engine {
	r := httpx.NewRouter(nil)
	r.Use(func(c *gin.Context) {
		if user != nil {
			c.Request = c.Request.WithContext(authmiddleware.WithUser(c.Request.Context(), *user))
		}
		c.Next()
	})
	return r
}

func do(r http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestRequireMember_BuildsAdminAndMemberPrincipalsAndRefusesTheRest(t *testing.T) {
	userID := uuid.New()
	for _, tc := range []struct {
		name    string
		user    *authmodel.User
		lookup  *lookupStub
		status  int
		lookups int
		can     bool
	}{
		{name: "admin passes without a lookup", user: &authmodel.User{ID: userID, Kind: authmodel.KindPlatformAdmin}, lookup: &lookupStub{}, status: http.StatusOK, can: true},
		{name: "member with a membership", user: &authmodel.User{ID: userID, Kind: authmodel.KindMember}, lookup: &lookupStub{found: true, member: model.Member{Permissions: setOf(t, "chat.use")}}, status: http.StatusOK, lookups: 1},
		{name: "member of another org is NOT_FOUND", user: &authmodel.User{ID: userID, Kind: authmodel.KindMember}, lookup: &lookupStub{}, status: http.StatusNotFound, lookups: 1},
		{name: "lookup failure is not an allow", user: &authmodel.User{ID: userID, Kind: authmodel.KindMember}, lookup: &lookupStub{err: stderrors.New("db down")}, status: http.StatusInternalServerError, lookups: 1},
		{name: "unknown kind holds nothing", user: &authmodel.User{ID: userID, Kind: "other"}, lookup: &lookupStub{found: true}, status: http.StatusForbidden},
		{name: "no session user", lookup: &lookupStub{found: true}, status: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := engineAs(tc.user)
			hits := 0
			var got model.Principal
			r.GET("/orgs/:orgId/x", RequireMember(tc.lookup), func(c *gin.Context) {
				hits++
				got, _ = PrincipalFromContext(c.Request.Context())
				c.Status(http.StatusOK)
			})
			rec := do(r, http.MethodGet, "/orgs/org-1/x")
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, tc.lookups, tc.lookup.calls)
			if tc.status != http.StatusOK {
				require.Zero(t, hits, "a refused request never reaches the handler")
				return
			}
			require.Equal(t, "org-1", got.OrgID)
			require.Equal(t, userID, got.UserID)
			require.Equal(t, tc.can, got.Can(permission.AgentsDelete))
		})
	}
}

func TestEnforce_LabelTable(t *testing.T) {
	admin := model.Principal{Kind: authmodel.KindPlatformAdmin}
	chatOnly := model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, "chat.use")}
	convRead := model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, "conversations.read")}
	editor := model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, "agents.update")}
	none := model.Principal{Kind: authmodel.KindMember}
	for _, tc := range []struct {
		name  string
		label Label
		who   model.Principal
		allow bool
	}{
		{"perm held", Perm(permission.AgentsUpdate), editor, true},
		{"perm implied read", Perm(permission.AgentsRead), editor, true},
		{"perm missing", Perm(permission.AgentsCreate), editor, false},
		{"perm admin", Perm(permission.AgentsDelete), admin, true},
		{"anyOf one", AnyOf(permission.ChatUse, permission.ConversationsRead), convRead, true},
		{"anyOf none", AnyOf(permission.ChatUse, permission.ConversationsRead), editor, false},
		{"ownerOr chat.use", OwnerOr(permission.ConversationsRead), chatOnly, true},
		{"ownerOr the code", OwnerOr(permission.ConversationsDelete), model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, "conversations.delete")}, true},
		{"ownerOr neither", OwnerOr(permission.ConversationsRead), editor, false},
		{"platformAdmin admin", PlatformAdmin(), admin, true},
		{"platformAdmin member", PlatformAdmin(), model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, "members.delete")}, false},
		{"authenticated member without anything", Authenticated(), none, true},
		{"appProxy label alone: member", AppProxy("path", resolveNothing), chatOnly, false},
		{"appProxy label alone: admin", AppProxy("path", resolveNothing), admin, true},
		{"zero label", Label{}, admin, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httpx.NewRouter(nil)
			r.Use(func(c *gin.Context) {
				c.Request = c.Request.WithContext(WithPrincipal(c.Request.Context(), tc.who))
				c.Next()
			})
			hits := 0
			r.GET("/x", enforce(tc.label, nil), func(c *gin.Context) { hits++; c.Status(http.StatusOK) })
			rec := do(r, http.MethodGet, "/x")
			if tc.allow {
				require.Equal(t, http.StatusOK, rec.Code)
				require.Equal(t, 1, hits)
				return
			}
			require.Equal(t, http.StatusForbidden, rec.Code)
			require.Contains(t, rec.Body.String(), `"FORBIDDEN"`)
			require.Zero(t, hits)
		})
	}
}

func TestEnforce_RouteWithoutOrgUsesTheSessionUser(t *testing.T) {
	for _, tc := range []struct {
		kind  authmodel.Kind
		label Label
		want  int
	}{
		{authmodel.KindPlatformAdmin, PlatformAdmin(), http.StatusOK},
		{authmodel.KindMember, PlatformAdmin(), http.StatusForbidden},
		{authmodel.KindMember, Authenticated(), http.StatusOK},
		{authmodel.KindMember, Perm(permission.ChatUse), http.StatusForbidden},
	} {
		r := httpx.NewRouter(nil)
		user := authmodel.User{ID: uuid.New(), Kind: tc.kind}
		r.Use(func(c *gin.Context) {
			c.Request = c.Request.WithContext(authmiddleware.WithUser(c.Request.Context(), user))
			c.Next()
		})
		r.GET("/x", enforce(tc.label, nil), func(c *gin.Context) { c.Status(http.StatusOK) })
		require.Equal(t, tc.want, do(r, http.MethodGet, "/x").Code, "%s %s", tc.kind, tc.label)
	}
	r := httpx.NewRouter(nil)
	r.GET("/x", enforce(Authenticated(), nil), func(c *gin.Context) { c.Status(http.StatusOK) })
	require.Equal(t, http.StatusUnauthorized, do(r, http.MethodGet, "/x").Code, "no user and no principal")
}

func TestDenyUnlabeled_RefusesARouteWithNoLabelAndNeverRunsItsHandler(t *testing.T) {
	reg := NewLabelRegistry(nil)
	r := httpx.NewRouter(nil)
	group := r.Group("", DenyUnlabeled(reg))
	hits := 0
	group.GET("/forgotten", func(c *gin.Context) { hits++; c.Status(http.StatusOK) })
	reg.Register(group, http.MethodGet, "/labeled", Authenticated(), func(c *gin.Context) { hits++; c.Status(http.StatusOK) })

	rec := do(r, http.MethodGet, "/forgotten")
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Zero(t, hits)
	require.Equal(t, http.StatusUnauthorized, do(r, http.MethodGet, "/labeled").Code, "labeled: gets past DenyUnlabeled to Enforce, which needs a user")
	// The label is per method: the same path under another method is unlabeled.
	group.POST("/labeled", func(c *gin.Context) { hits++ })
	require.Equal(t, http.StatusForbidden, do(r, http.MethodPost, "/labeled").Code)
	require.Zero(t, hits)
}

func TestRegister_RefusesInvalidLabelsAndDuplicates(t *testing.T) {
	reg := NewLabelRegistry(nil)
	g := httpx.NewRouter(nil).Group("")
	noop := func(*gin.Context) {}
	require.Panics(t, func() { reg.Register(g, http.MethodGet, "/a", Label{}, noop) }, "zero label")
	require.Panics(t, func() { reg.Register(g, http.MethodGet, "/a", Perm("agents.fly"), noop) }, "unknown code")
	require.Panics(t, func() { reg.Register(g, http.MethodGet, "/a", AnyOf(), noop) }, "empty anyOf")
	reg.Register(g, http.MethodGet, "/a", Perm(permission.AgentsRead), noop)
	require.Panics(t, func() { reg.Register(g, http.MethodGet, "/a", Perm(permission.AgentsRead), noop) }, "duplicate")
	label, ok := reg.Lookup(http.MethodGet, "/a")
	require.True(t, ok)
	require.Equal(t, "perm(agents.read)", label.String())
	require.Equal(t, []string{"GET /a perm(agents.read)"}, reg.Entries())
}

func TestContextPrincipalReader_IsUnauthenticatedWithoutAPrincipal(t *testing.T) {
	_, err := ContextPrincipalReader{}.Principal(context.Background())
	require.Error(t, err)
	want := model.Principal{UserID: uuid.New(), Kind: authmodel.KindMember}
	got, err := ContextPrincipalReader{}.Principal(WithPrincipal(context.Background(), want))
	require.NoError(t, err)
	require.Equal(t, want, got)
}

func resolveNothing(string, string) (Label, string) { return PlatformAdmin(), "" }

func TestEnforce_AppProxyResolvesLabelPerPath(t *testing.T) {
	chatOnly := model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, "chat.use")}
	resolve := func(_, path string) (Label, string) {
		if path == "/open" {
			return Perm(permission.ChatUse), "open"
		}
		return PlatformAdmin(), "other"
	}
	r := httpx.NewRouter(nil)
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(WithPrincipal(c.Request.Context(), chatOnly))
		c.Next()
	})
	r.GET("/x/*path", enforce(AppProxy("path", resolve), nil), func(c *gin.Context) { c.Status(http.StatusOK) })
	require.Equal(t, http.StatusOK, do(r, http.MethodGet, "/x/open").Code)
	require.Equal(t, http.StatusForbidden, do(r, http.MethodGet, "/x/secret").Code)
}
