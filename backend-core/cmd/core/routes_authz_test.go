package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	customappcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/controller"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

// unauthenticatedRoutes are the routes that deliberately sit outside RequireSession, so they carry no label. The list
// is explicit: a new route is labeled unless a person adds it here and a reviewer sees it.
var unauthenticatedRoutes = map[string]bool{
	http.MethodGet + " /healthz":                        true,
	http.MethodGet + " /readyz":                         true,
	http.MethodGet + " " + customappcontroller.JWKSPath: true,
	http.MethodPost + " " + loginPath:                   true,
	// The login page asks which sign-in methods exist before anyone has a session.
	http.MethodGet + " " + authcontroller.ProvidersPath: true,
}

// unauthenticatedPrefixes are the public families: the Google sign-in routes (RBAC B7 adds them) and the widget's
// public API.
var unauthenticatedPrefixes = []string{"/api/v1/auth/google/", "/public/"}

func isUnauthenticated(method, path string) bool {
	if unauthenticatedRoutes[method+" "+path] {
		return true
	}
	for _, prefix := range unauthenticatedPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

const (
	authzOrgA    = "3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"
	authzOrgB    = "8a1c7d52-6e0b-4f93-a2d4-5b7c9e1f3a68"
	authzDummyID = "7a6dc18f-0000-4000-8000-000000000007"
)

// membershipStub knows one membership: the user is a member of orgA with the permissions the test gives.
type membershipStub struct{ permissions permission.Set }

func (m membershipStub) Find(_ context.Context, orgID string, _ uuid.UUID) (membermodel.Member, bool, error) {
	if orgID != authzOrgA {
		return membermodel.Member{}, false, nil
	}
	return membermodel.Member{OrgID: orgID, Permissions: m.permissions}, true, nil
}

func allPermissions(t *testing.T) permission.Set {
	t.Helper()
	codes := make([]string, 0, len(permission.All))
	for _, code := range permission.All {
		codes = append(codes, string(code))
	}
	set, err := permission.Normalize(codes)
	require.NoError(t, err)
	return set
}

// handlerProbe replaces every real handler with a stub that counts its runs, so a test can prove which requests got
// past the middleware chain (a nil-service controller would not fail loudly on every route).
type handlerProbe struct{ hits map[string]int }

func (p *handlerProbe) observe(method, path string, _ gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		p.hits[method+" "+path]++
		c.Status(http.StatusOK)
	}
}

func (p *handlerProbe) total() int {
	n := 0
	for _, hits := range p.hits {
		n += hits
	}
	return n
}

func wiredEngine(t *testing.T, kind authmodel.Kind, held permission.Set) (http.Handler, *membermiddleware.LabelRegistry, []ginRoute) {
	t.Helper()
	engine, labels, routes, _ := probedEngine(t, kind, held)
	return engine, labels, routes
}

func probedEngine(t *testing.T, kind authmodel.Kind, held permission.Set) (http.Handler, *membermiddleware.LabelRegistry, []ginRoute, *handlerProbe) {
	t.Helper()
	labels := membermiddleware.NewLabelRegistry(nil)
	probe := &handlerProbe{hits: map[string]int{}}
	r := httpx.NewRouter(nil)
	registerRoutes(r, testControllers(), middlewares{
		authService: sessionStub{kind: kind}, organizations: readyOrgs{}, members: membershipStub{permissions: held},
		labels: labels, requestTimeout: time.Second, observeHandler: probe.observe,
	})
	routes := make([]ginRoute, 0)
	for _, route := range r.Routes() {
		routes = append(routes, ginRoute{method: route.Method, path: route.Path})
	}
	return r, labels, routes, probe
}

type ginRoute struct{ method, path string }

// concretePath fills the route's parameters: the org the test names, a dummy id for every other parameter.
func concretePath(pattern, orgID string) string {
	parts := strings.Split(pattern, "/")
	for i, part := range parts {
		switch {
		case part == ":orgId":
			parts[i] = orgID
		case strings.HasPrefix(part, ":"):
			parts[i] = authzDummyID
		case strings.HasPrefix(part, "*"):
			parts[i] = "x"
		}
	}
	return strings.Join(parts, "/")
}

func serve(h http.Handler, method, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.AddCookie(&http.Cookie{Name: "thomas_session", Value: "s"})
	req.Header.Set("X-CSRF-Token", testCSRFToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRoutes_EveryAuthenticatedRouteHasALabel(t *testing.T) {
	_, labels, routes := wiredEngine(t, authmodel.KindPlatformAdmin, nil)
	known := map[permission.Code]bool{}
	for _, code := range permission.All {
		known[code] = true
	}
	seen := map[string]bool{}
	var unlabeled []string
	for _, route := range routes {
		key := route.method + " " + route.path
		label, labeled := labels.Lookup(route.method, route.path)
		if isUnauthenticated(route.method, route.path) {
			require.False(t, labeled, "%s is public by design and must not carry a label", key)
			continue
		}
		seen[key] = true
		if !labeled {
			unlabeled = append(unlabeled, key)
			continue
		}
		for _, code := range label.Codes() {
			require.True(t, known[code], "%s names the unknown permission %q", key, code)
		}
	}
	sort.Strings(unlabeled)
	require.Empty(t, unlabeled, "label these routes through labeledRoutes, or add them to unauthenticatedRoutes with a reason")
	for _, entry := range labels.Entries() {
		method, rest, _ := strings.Cut(entry, " ")
		path, _, _ := strings.Cut(rest, " ")
		require.True(t, seen[method+" "+path], "label for %s %s has no route", method, path)
	}
}

// A member of org A, holding every permission there, must not reach any route of org B, and a route with no org
// answers FORBIDDEN unless it is open to every signed-in user by design. engine.Routes() does not show middleware,
// so this drives real requests through the wired chain.
func TestRoutes_EveryRouteRefusesAForeignNonMember(t *testing.T) {
	engine, _, routes, probe := probedEngine(t, authmodel.KindMember, allPermissions(t))
	checked := 0
	for _, route := range routes {
		if isUnauthenticated(route.method, route.path) {
			continue
		}
		hasOrg := strings.Contains(route.path, ":orgId")
		if !hasOrg && openToEveryMember(route.method, route.path) {
			continue
		}
		rec := serve(engine, route.method, concretePath(route.path, authzOrgB))
		if hasOrg {
			require.Equal(t, http.StatusNotFound, rec.Code, "%s %s", route.method, route.path)
			require.Contains(t, rec.Body.String(), `"NOT_FOUND"`)
		} else {
			require.Equal(t, http.StatusForbidden, rec.Code, "%s %s", route.method, route.path)
		}
		checked++
	}
	require.Greater(t, checked, 100, "the walk must cover the real route table")
	require.Zero(t, probe.total(), "no handler ran for a request to a foreign org: %v", probe.hits)
}

// openToEveryMember lists the routes with no org that any signed-in user may call: the Authenticated label's fixed list.
func openToEveryMember(method, path string) bool {
	switch method + " " + path {
	case "POST /api/v1/auth/logout", "GET /api/v1/auth/me", "GET /api/v1/orgs",
		"GET /api/v1/mcp/oauth/callback", "GET /api/v1/google/oauth/callback":
		return true
	}
	return false
}

// Even the member's own org is closed to routes that are not theirs: platform routes and the org-level admin routes
// answer FORBIDDEN, the admin passes the permission check on all of them.
func TestRoutes_PlatformRoutesArePlatformAdmin(t *testing.T) {
	platform := []string{
		"GET /api/v1/providers", "POST /api/v1/providers", "PATCH /api/v1/providers/:providerId", "DELETE /api/v1/providers/:providerId",
		"POST /api/v1/providers/:providerId/test", "POST /api/v1/providers/:providerId/sync",
		"GET /api/v1/models", "POST /api/v1/models", "PATCH /api/v1/models/:modelId", "DELETE /api/v1/models/:modelId",
		"POST /api/v1/models/:modelId/reset", "POST /api/v1/models/:modelId/test",
		"GET /api/v1/model-roles", "PUT /api/v1/model-roles/:role", "DELETE /api/v1/model-roles/:role",
		"GET /api/v1/budget", "PUT /api/v1/budget", "POST /api/v1/budget/raise-today",
		"GET /api/v1/usage", "GET /api/v1/usage/days", "GET /api/v1/usage/models", "GET /api/v1/usage/roles", "GET /api/v1/usage/tools",
		"POST /api/v1/orgs", "PATCH /api/v1/orgs/:orgId", "DELETE /api/v1/orgs/:orgId", "POST /api/v1/orgs/:orgId/restore",
		"POST /api/v1/orgs/:orgId/provision", "GET /api/v1/apps/signing-keys",
		"GET /api/v1/orgs/:orgId/model-roles", "PUT /api/v1/orgs/:orgId/model-roles/:role", "DELETE /api/v1/orgs/:orgId/model-roles/:role",
		"GET /api/v1/orgs/:orgId/budget", "PUT /api/v1/orgs/:orgId/budget", "POST /api/v1/orgs/:orgId/budget/raise-today",
		"GET /api/v1/orgs/:orgId/apps/ragx/*path", "POST /api/v1/orgs/:orgId/apps/ragx/*path",
	}
	member, _, _ := wiredEngine(t, authmodel.KindMember, allPermissions(t))
	admin, labels, routes := wiredEngine(t, authmodel.KindPlatformAdmin, nil)
	registered := map[string]bool{}
	for _, route := range routes {
		registered[route.method+" "+route.path] = true
	}
	for _, entry := range platform {
		method, path, _ := strings.Cut(entry, " ")
		require.True(t, registered[entry], "%s is not a route any more; update this table", entry)
		_, labeled := labels.Lookup(method, path)
		require.True(t, labeled, entry)
		rec := serve(member, method, concretePath(path, authzOrgA))
		require.Equal(t, http.StatusForbidden, rec.Code, "a member with every permission must not reach %s", entry)
		require.NotEqual(t, http.StatusForbidden, serve(admin, method, concretePath(path, authzOrgA)).Code, "the admin passes the label of %s", entry)
	}
}

// Deny by default at runtime: a route whose label is missing from the registry is refused on every group derived
// from RequireSession, including the chat stream's, even for the admin. The route test catches the mistake at build
// time; this proves the runtime does not rely on it.
func TestRoutes_AnUnlabeledRouteIsDeniedOnEveryGroup(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/auth/me"},                     // session group
		{http.MethodGet, "/api/v1/orgs/:orgId"},                 // org record, behind RequireMember
		{http.MethodGet, "/api/v1/orgs/:orgId/agents"},          // orgScoped
		{http.MethodPost, "/api/v1/orgs/:orgId/chat"},           // stream
		{http.MethodGet, "/api/v1/orgs/:orgId/apps/ragx/*path"}, // app proxy
	} {
		engine, labels, _, probe := probedEngine(t, authmodel.KindPlatformAdmin, nil)
		require.Equal(t, http.StatusOK, serve(engine, route.method, concretePath(route.path, authzOrgA)).Code,
			"%s %s passes while labeled", route.method, route.path)
		require.Equal(t, 1, probe.total())
		labels.Remove(route.method, route.path)
		rec := serve(engine, route.method, concretePath(route.path, authzOrgA))
		require.Equal(t, http.StatusForbidden, rec.Code, "%s %s", route.method, route.path)
		require.Equal(t, 1, probe.total(), "the unlabeled route's handler must not run again")
	}
}

// The chat stream carries the same member and label checks as every org route (it is its own gin group).
func TestRoutes_TheChatStreamChecksMembershipAndTheChatPermission(t *testing.T) {
	chatOnly, err := permission.Normalize([]string{string(permission.ChatUse)})
	require.NoError(t, err)
	engine, _, _ := wiredEngine(t, authmodel.KindMember, chatOnly)
	chat := "/api/v1/orgs/" + authzOrgB + "/chat"
	require.Equal(t, http.StatusNotFound, serve(engine, http.MethodPost, chat).Code, "a foreign org is NOT_FOUND")

	noChat, err := permission.Normalize([]string{string(permission.AgentsRead)})
	require.NoError(t, err)
	engine, _, _ = wiredEngine(t, authmodel.KindMember, noChat)
	rec := serve(engine, http.MethodPost, "/api/v1/orgs/"+authzOrgA+"/chat")
	require.Equal(t, http.StatusForbidden, rec.Code, "a member without chat.use cannot start a chat")
}

// The conversation list is open to every member of the org (owner decision 2026-12-06): its service scopes the rows by
// permission and never refuses, so even a member holding no permission at all reaches the handler. Every other
// conversation route keeps its own label.
func TestRoutes_AnyOrgMemberListsConversations(t *testing.T) {
	none, err := permission.Normalize(nil)
	require.NoError(t, err)
	engine, _, _, probe := probedEngine(t, authmodel.KindMember, none)
	list := "/api/v1/orgs/" + authzOrgA + "/conversations"
	require.Equal(t, http.StatusOK, serve(engine, http.MethodGet, list).Code, "a member with no permission lists their own")
	require.Equal(t, 1, probe.hits["GET /api/v1/orgs/:orgId/conversations"], "the handler ran")
	require.Equal(t, http.StatusForbidden, serve(engine, http.MethodGet, list+"/"+authzDummyID).Code, "reading one still needs chat.use or conversations.read")
	require.Equal(t, http.StatusForbidden, serve(engine, http.MethodGet, list+"/"+authzDummyID+"/messages").Code)
	require.Equal(t, http.StatusNotFound, serve(engine, http.MethodGet, "/api/v1/orgs/"+authzOrgB+"/conversations").Code, "a foreign org is still NOT_FOUND")
}
