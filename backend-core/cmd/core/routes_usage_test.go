package main

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

var usageRoutes = []string{"/api/v1/usage", "/api/v1/usage/days", "/api/v1/usage/models", "/api/v1/usage/roles", "/api/v1/usage/tools"}

func setOf(t *testing.T, codes ...permission.Code) permission.Set {
	t.Helper()
	raw := make([]string, len(codes))
	for i, code := range codes {
		raw[i] = string(code)
	}
	set, err := permission.Normalize(raw)
	require.NoError(t, err)
	return set
}

// Spec §6.4: with orgId=<own org> a member holding usage.read reaches every /usage route, and the handler runs.
func TestUsage_MemberOwnOrgWithUsageRead(t *testing.T) {
	engine, _, _, probe := probedEngine(t, authmodel.KindMember, setOf(t, permission.UsageRead))
	for _, route := range usageRoutes {
		rec := serve(engine, http.MethodGet, route+"?orgId="+authzOrgA)
		require.Equal(t, http.StatusOK, rec.Code, route+": "+rec.Body.String())
	}
	require.Equal(t, len(usageRoutes), probe.total(), "every route reached its handler")
}

// Without an org the route is the operator's all-tenant view; a member never gets it, even with usage.read. A member
// without usage.read is refused for their own org as well. No handler runs for any of these.
func TestUsage_MemberNoOrgParamForbidden(t *testing.T) {
	withUsage, _, _, probe := probedEngine(t, authmodel.KindMember, setOf(t, permission.UsageRead))
	for _, route := range usageRoutes {
		for _, query := range []string{"", "?orgId="} {
			rec := serve(withUsage, http.MethodGet, route+query)
			require.Equal(t, http.StatusForbidden, rec.Code, route+query)
			require.Contains(t, rec.Body.String(), `"FORBIDDEN"`)
		}
	}
	without, _, _, probeWithout := probedEngine(t, authmodel.KindMember, setOf(t, permission.ChatUse, permission.AgentsRead))
	for _, route := range usageRoutes {
		rec := serve(without, http.MethodGet, route+"?orgId="+authzOrgA)
		require.Equal(t, http.StatusForbidden, rec.Code, "a member of the org without usage.read: "+route)
	}
	require.Zero(t, probe.total()+probeWithout.total(), "no handler ran")
}

// An org the member does not belong to answers NOT_FOUND, the same as an unknown org, before any permission is looked at.
func TestUsage_MemberForeignOrgNotFound(t *testing.T) {
	engine, _, _, probe := probedEngine(t, authmodel.KindMember, setOf(t, permission.UsageRead))
	for _, route := range usageRoutes {
		rec := serve(engine, http.MethodGet, route+"?orgId="+authzOrgB)
		require.Equal(t, http.StatusNotFound, rec.Code, route)
		require.Contains(t, rec.Body.String(), `"NOT_FOUND"`)
	}
	require.Zero(t, probe.total())
}

// The admin keeps the all-tenant view with no orgId, and may name any org.
func TestUsage_AdminWithAndWithoutOrg(t *testing.T) {
	engine, _, _, probe := probedEngine(t, authmodel.KindPlatformAdmin, nil)
	for _, route := range usageRoutes {
		require.Equal(t, http.StatusOK, serve(engine, http.MethodGet, route).Code, route)
		require.Equal(t, http.StatusOK, serve(engine, http.MethodGet, route+"?orgId="+authzOrgB).Code, route)
	}
	require.Equal(t, 2*len(usageRoutes), probe.total())
}

// The org budget routes stay the operator's: usage.read opens usage, never the caps.
func TestUsage_OrgBudgetStaysAdminOnly(t *testing.T) {
	engine, _, _, _ := probedEngine(t, authmodel.KindMember, allPermissions(t))
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/orgs/" + authzOrgA + "/budget"},
		{http.MethodPut, "/api/v1/orgs/" + authzOrgA + "/budget"},
		{http.MethodGet, "/api/v1/budget"},
	} {
		require.Equal(t, http.StatusForbidden, serve(engine, route.method, route.path).Code, route.method+" "+route.path)
	}
}
