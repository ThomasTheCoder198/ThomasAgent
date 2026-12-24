package middleware

import (
	"context"
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
)

const orgQueryParam = "orgId"

// orgQueryEngine serves GET /usage behind OrgQuery(usage.read); reached counts the handler runs and seen keeps the
// principal the handler found in its context.
func orgQueryEngine(user authmodel.User, lookup MembershipLookup, reached *int, seen *model.Principal) http.Handler {
	engine := engineAs(&user)
	NewLabelRegistry(nil).Register(&engine.RouterGroup, http.MethodGet, "/usage", OrgQuery(orgQueryParam, permission.UsageRead, lookup),
		func(c *gin.Context) {
			*reached++
			if p, ok := PrincipalFromContext(c.Request.Context()); ok {
				*seen = p
			}
			c.Status(http.StatusOK)
		})
	return engine
}

func TestOrgQuery_DecidesByTheOrgInTheQuery(t *testing.T) {
	member := authmodel.User{ID: uuid.New(), Kind: authmodel.KindMember}
	admin := authmodel.User{ID: uuid.New(), Kind: authmodel.KindPlatformAdmin}
	holds := &lookupStub{found: true, member: model.Member{OrgID: "org-a", Permissions: setOf(t, string(permission.UsageRead))}}
	lacks := &lookupStub{found: true, member: model.Member{OrgID: "org-a", Permissions: setOf(t, string(permission.ChatUse))}}
	stranger := &lookupStub{found: false}

	for name, tc := range map[string]struct {
		user      authmodel.User
		lookup    MembershipLookup
		query     string
		wantCode  int
		wantReach int
		wantLooks int
	}{
		"admin without an org":          {admin, holds, "", http.StatusOK, 1, 0},
		"admin with any org":            {admin, stranger, "?orgId=whatever", http.StatusOK, 1, 0},
		"member with permission":        {member, holds, "?orgId=org-a", http.StatusOK, 1, 1},
		"member without an org":         {member, holds, "", http.StatusForbidden, 0, 0},
		"member with an empty org":      {member, holds, "?orgId=", http.StatusForbidden, 0, 0},
		"member without the permission": {member, lacks, "?orgId=org-a", http.StatusForbidden, 0, 1},
		"member of another org":         {member, stranger, "?orgId=org-b", http.StatusNotFound, 0, 1},
		"no lookup wired fails closed":  {member, nil, "?orgId=org-a", http.StatusForbidden, 0, 0},
		"unknown account kind":          {authmodel.User{ID: uuid.New(), Kind: "ghost"}, holds, "?orgId=org-a", http.StatusForbidden, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			reached, seen := 0, model.Principal{}
			before := 0
			if stub, ok := tc.lookup.(*lookupStub); ok {
				before = stub.calls // the stubs are shared by the cases, so compare what this request added
			}
			rec := do(orgQueryEngine(tc.user, tc.lookup, &reached, &seen), http.MethodGet, "/usage"+tc.query)

			require.Equal(t, tc.wantCode, rec.Code, rec.Body.String())
			require.Equal(t, tc.wantReach, reached)
			if stub, ok := tc.lookup.(*lookupStub); ok {
				require.Equal(t, tc.wantLooks, stub.calls-before)
			}
			if tc.wantCode == http.StatusOK && tc.user.Kind == authmodel.KindMember {
				require.Equal(t, "org-a", seen.OrgID, "the handler sees the principal of the named org")
			}
		})
	}
}

func TestOrgQuery_LabelIsRegisteredLikeAnyOther(t *testing.T) {
	require.Equal(t, "orgQuery(usage.read)", OrgQuery(orgQueryParam, permission.UsageRead, nil).String())
	require.Equal(t, []permission.Code{permission.UsageRead}, OrgQuery(orgQueryParam, permission.UsageRead, nil).Codes())
	engine := engineAs(nil)
	require.Panics(t, func() {
		NewLabelRegistry(nil).Register(&engine.RouterGroup, http.MethodGet, "/x", OrgQuery(orgQueryParam, "usage.bogus", nil), func(*gin.Context) {})
	}, "an unknown code is a wiring bug")
	require.Panics(t, func() {
		NewLabelRegistry(nil).Register(&engine.RouterGroup, http.MethodGet, "/y", OrgQuery("", permission.UsageRead, nil), func(*gin.Context) {})
	}, "no query parameter names no org")
}

func TestSeesMoney(t *testing.T) {
	ctx := func(p model.Principal) context.Context { return WithPrincipal(context.Background(), p) }
	require.True(t, SeesMoney(context.Background()), "no principal (worker, test) keeps the amounts")
	require.True(t, SeesMoney(ctx(model.Principal{Kind: authmodel.KindPlatformAdmin})))
	require.True(t, SeesMoney(ctx(model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, string(permission.UsageRead))})))
	require.False(t, SeesMoney(ctx(model.Principal{Kind: authmodel.KindMember, Permissions: setOf(t, string(permission.ChatUse))})))
}
