package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/model"
	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	membercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/controller"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	orgcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/controller"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const authzCSRF = "csrf-for-authz-tests"

// authzFixture mounts the real session, membership, org and members layers on a real database, in the same group
// order as cmd/core/routes.go, with two probe routes standing in for the agents handlers.
type authzFixture struct {
	pool   *pgxpool.Pool
	router http.Handler
	logs   *bytes.Buffer
	admin  uuid.UUID
	// tokens maps a user id to the raw session token.
	tokens map[uuid.UUID]string
	orgA   string
	orgB   string
}

func newAuthzFixture(t *testing.T) *authzFixture {
	t.Helper()
	auth, _ := newAuthFixture(t)
	pool := auth.pool
	logs := &bytes.Buffer{}
	log := logger(t, logs)
	f := &authzFixture{pool: pool, logs: logs, tokens: map[uuid.UUID]string{}}
	admin, _, err := auth.users.FindUserByEmail(tenant.WithID(t.Context(), tenant.PlatformID), ownerEmail)
	require.NoError(t, err)
	f.admin = admin.ID
	f.orgA = f.seedOrg(t, "Alpha org", "ready")
	f.orgB = f.seedOrg(t, "Bravo org", "ready")
	f.session(t, f.admin)

	directory := memberservice.NewMembershipDirectory(pool, memberrepository.NewMemberRepo)
	policy := retry.NewPolicy(config.RetryConfig{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
	organizations := orgservice.NewOrganizationService(pool, orgrepository.NewOrganizationRepo(), nil, policy, uuid.NewString,
		orgservice.WithMemberOrgs(directory))
	members := membercontroller.NewMemberController(memberservice.NewMemberService(memberservice.MemberServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), NewRepo: memberrepository.NewMemberRepo, Users: authrepository.NewUserRepo(pool),
		Principals: membermiddleware.ContextPrincipalReader{}, Audit: audit.NewWriter(), Enqueue: platformjobs.EnqueueOutbox,
		Members: config.MembersConfig{InviteTTL: membersInviteTT}, Now: time.Now,
	}), testMaxBodyBytes, testListLimits, time.Now)
	orgs := orgcontroller.NewOrganizationController(organizations, testMaxBodyBytes, testListLimits, 0)
	me := authcontroller.NewAuthController(authcontroller.AuthControllerParams{AuthService: auth, Memberships: directory})

	reg := membermiddleware.NewLabelRegistry(log)
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(log))
	session := router.Group("", authmiddleware.RequireSession(auth, false), membermiddleware.DenyUnlabeled(reg))
	member := membermiddleware.RequireMember(directory)
	reg.Register(session, http.MethodGet, "/api/v1/auth/me", membermiddleware.Authenticated(), me.HandleMe)
	reg.Register(session, http.MethodGet, "/api/v1/orgs", membermiddleware.Authenticated(), orgs.HandleListOrganizations)
	reg.Register(session, http.MethodGet, "/api/v1/providers", membermiddleware.PlatformAdmin(), func(c *gin.Context) { c.Status(http.StatusOK) })
	orgPath := session.Group("", member)
	reg.Register(orgPath, http.MethodGet, "/api/v1/orgs/:orgId", membermiddleware.Authenticated(), orgs.HandleGetOrganization)
	orgScoped := session.Group("", member, orgmiddleware.RequireOrg(organizations))
	reg.Register(orgScoped, http.MethodGet, "/api/v1/orgs/:orgId/agents", membermiddleware.Perm(permission.AgentsRead), func(c *gin.Context) { c.Status(http.StatusOK) })
	reg.Register(orgScoped, http.MethodPost, "/api/v1/orgs/:orgId/agents", membermiddleware.Perm(permission.AgentsCreate), func(c *gin.Context) { c.Status(http.StatusCreated) })
	reg.Register(orgScoped, http.MethodGet, membercontroller.CollectionPath, membermiddleware.Perm(permission.MembersRead), members.HandleListMembers)
	reg.Register(orgScoped, http.MethodPost, membercontroller.CollectionPath, membermiddleware.Perm(permission.MembersCreate), members.HandleInviteMember)
	reg.Register(orgScoped, http.MethodPatch, membercontroller.ItemPath, membermiddleware.Perm(permission.MembersUpdate), members.HandleUpdateMember)
	reg.Register(orgScoped, http.MethodDelete, membercontroller.ItemPath, membermiddleware.Perm(permission.MembersDelete), members.HandleDeleteMember)
	for _, method := range appmodel.ForwardedMethods() {
		reg.Register(orgScoped, method, proxyTestRoute, appmodel.AppProxyLabel(), func(c *gin.Context) { c.Status(http.StatusOK) })
	}
	f.router = router
	return f
}

func (f *authzFixture) seedOrg(t *testing.T, name, ragxStatus string) string {
	t.Helper()
	id := uuid.NewString()
	_, err := f.pool.Exec(context.Background(), `INSERT INTO organizations (id, tenant_id, name, external_parsing, ragx_status, settings_synced)
		VALUES ($1, $2, $3, false, $4, true)`, id, tenant.PlatformID, name, ragxStatus)
	require.NoError(t, err)
	return id
}

// session stores a session row for the user (the runbook's SQL) and remembers its raw token.
func (f *authzFixture) session(t *testing.T, userID uuid.UUID) {
	t.Helper()
	token := uuid.NewString() + uuid.NewString()
	f.tokens[userID] = token
	hash := sha256.Sum256([]byte(token))
	_, err := f.pool.Exec(context.Background(), `INSERT INTO sessions (tenant_id, user_id, token_hash, csrf_token, expires_at)
		VALUES ($1, $2, $3, $4, now() + interval '1 hour')`, tenant.PlatformID, userID, hash[:], authzCSRF)
	require.NoError(t, err)
}

// member creates a member user with a session and an active membership of org holding exactly the given codes.
func (f *authzFixture) member(t *testing.T, email string, codes ...string) uuid.UUID {
	t.Helper()
	user, err := authrepository.NewUserRepo(f.pool).InsertMember(tenant.WithID(t.Context(), tenant.PlatformID), email, "Name "+email, "sub-"+email)
	require.NoError(t, err)
	f.session(t, user.ID)
	f.join(t, f.orgA, user.ID, email, codes...)
	return user.ID
}

func (f *authzFixture) join(t *testing.T, org string, userID uuid.UUID, email string, codes ...string) {
	t.Helper()
	set, err := permission.Normalize(codes)
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), `INSERT INTO org_members (tenant_id, email, user_id, permissions, status, invited_by, invite_expires_at, joined_at, email_status)
		VALUES ($1, $2, $3, $4, 'active', $5, now() + interval '1 day', now(), 'sent')`, org, email, userID, set.Strings(), f.admin)
	require.NoError(t, err)
}

func (f *authzFixture) call(user uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: "thomas_session", Value: f.tokens[user]})
	req.Header.Set("X-CSRF-Token", authzCSRF)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

func (f *authzFixture) orgPath(org, rest string) string { return "/api/v1/orgs/" + org + rest }

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return errCode(t, rec)
}

func TestOrgs_GetForeignOrgIsNotFound(t *testing.T) {
	f := newAuthzFixture(t)
	member := f.member(t, "m@example.test", "chat.use")

	own := f.call(member, http.MethodGet, f.orgPath(f.orgA, ""), "")
	require.Equal(t, http.StatusOK, own.Code, own.Body.String())
	foreign := f.call(member, http.MethodGet, f.orgPath(f.orgB, ""), "")
	unknown := f.call(member, http.MethodGet, f.orgPath(uuid.NewString(), ""), "")
	require.Equal(t, http.StatusNotFound, foreign.Code)
	require.Equal(t, "NOT_FOUND", codeOf(t, foreign))
	require.Equal(t, http.StatusNotFound, unknown.Code)
	require.Equal(t, codeOf(t, unknown), codeOf(t, foreign), "an org that exists answers like one that does not")
	require.Equal(t, http.StatusOK, f.call(f.admin, http.MethodGet, f.orgPath(f.orgB, ""), "").Code)
}

// Review Focus 1: a non-member learns nothing about the state of another org.
func TestAuthz_NonMemberGetsNotFoundBeforeOrgStatus(t *testing.T) {
	f := newAuthzFixture(t)
	member := f.member(t, "m@example.test", "chat.use")
	deleting := f.seedOrg(t, "Deleting org", "deleting")
	pending := f.seedOrg(t, "Pending org", "pending")
	softDeleted := f.seedOrg(t, "Soft deleted org", "ready")
	_, err := f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '30 days' WHERE id = $1`, softDeleted)
	require.NoError(t, err)

	for name, org := range map[string]string{"deleting": deleting, "not provisioned": pending, "soft deleted": softDeleted} {
		rec := f.call(member, http.MethodGet, f.orgPath(org, "/agents"), "")
		require.Equal(t, http.StatusNotFound, rec.Code, name)
		require.Equal(t, "NOT_FOUND", codeOf(t, rec), name)
	}
	require.Equal(t, "ORG_DELETING", codeOf(t, f.call(f.admin, http.MethodGet, f.orgPath(deleting, "/agents"), "")), "the admin still learns the state")
	require.Equal(t, "ORG_NOT_PROVISIONED", codeOf(t, f.call(f.admin, http.MethodGet, f.orgPath(pending, "/agents"), "")))

	// A member of the pending org is allowed to hear its state.
	f.join(t, pending, member, "m@example.test", "agents.read")
	require.Equal(t, "ORG_NOT_PROVISIONED", codeOf(t, f.call(member, http.MethodGet, f.orgPath(pending, "/agents"), "")))
}

func TestAuthz_MemberMissingPermissionIsForbidden(t *testing.T) {
	f := newAuthzFixture(t)
	const email = "chatter@example.test"
	member := f.member(t, email, "chat.use", "agents.read", "conversations.read")

	require.Equal(t, http.StatusOK, f.call(member, http.MethodGet, f.orgPath(f.orgA, "/agents"), "").Code)
	rec := f.call(member, http.MethodPost, f.orgPath(f.orgA, "/agents"), `{}`)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, "FORBIDDEN", codeOf(t, rec))
	require.Equal(t, http.StatusForbidden, f.call(member, http.MethodGet, "/api/v1/providers", "").Code)
	require.Equal(t, http.StatusForbidden, f.call(member, http.MethodGet, f.orgPath(f.orgA, "/members"), "").Code)
	require.Equal(t, http.StatusNotFound, f.call(member, http.MethodGet, f.orgPath(f.orgB, "/agents"), "").Code)

	// The refusal is logged once at the boundary, with the label and the code, never with the address.
	f.logs.Reset()
	require.Equal(t, http.StatusForbidden, f.call(member, http.MethodPost, f.orgPath(f.orgA, "/agents"), `{}`).Code)
	var denied []string
	for _, line := range strings.Split(f.logs.String(), "\n") {
		if strings.Contains(line, "FORBIDDEN") || strings.Contains(line, "permission denied") {
			denied = append(denied, line)
		}
	}
	require.Len(t, denied, 1, "one refusal, one log line: %v", denied)
	require.Contains(t, denied[0], `"level":"WARN"`)
	require.Contains(t, denied[0], `"msg":"permission denied"`)
	require.Contains(t, denied[0], "perm(agents.create)")
	require.Contains(t, denied[0], `"error_code":"FORBIDDEN"`)
	require.Contains(t, denied[0], "request_id")
	require.NotContains(t, f.logs.String(), email, "no email address in any log line")
}

// Review Focus 3: permissions are read on every request, so an edit applies at once.
func TestAuthz_PermissionChangeAppliesNextRequest(t *testing.T) {
	f := newAuthzFixture(t)
	member := f.member(t, "grow@example.test", "chat.use")
	agents := f.orgPath(f.orgA, "/agents")
	require.Equal(t, http.StatusForbidden, f.call(member, http.MethodPost, agents, `{}`).Code)

	var memberRow string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id::text FROM org_members WHERE user_id = $1`, member).Scan(&memberRow))
	patch := f.call(f.admin, http.MethodPatch, f.orgPath(f.orgA, "/members/"+memberRow), `{"permissions":["chat.use","agents.create"]}`)
	require.Equal(t, http.StatusOK, patch.Code, patch.Body.String())
	require.Equal(t, http.StatusCreated, f.call(member, http.MethodPost, agents, `{}`).Code, "the same session, the very next request")

	patch = f.call(f.admin, http.MethodPatch, f.orgPath(f.orgA, "/members/"+memberRow), `{"permissions":["chat.use"]}`)
	require.Equal(t, http.StatusOK, patch.Code)
	require.Equal(t, http.StatusForbidden, f.call(member, http.MethodPost, agents, `{}`).Code, "and a removed permission is gone at once")

	require.Equal(t, http.StatusNoContent, f.call(f.admin, http.MethodDelete, f.orgPath(f.orgA, "/members/"+memberRow), "").Code)
	require.Equal(t, http.StatusUnauthorized, f.call(member, http.MethodGet, agents, "").Code, "the last membership is gone, so is the session")
}

func TestAuthz_AdminBypasses(t *testing.T) {
	f := newAuthzFixture(t)
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, f.orgPath(f.orgA, "/agents"), http.StatusOK},
		{http.MethodPost, f.orgPath(f.orgB, "/agents"), http.StatusCreated},
		{http.MethodGet, f.orgPath(f.orgB, "/members"), http.StatusOK},
		{http.MethodGet, "/api/v1/providers", http.StatusOK},
		{http.MethodGet, f.orgPath(f.orgB, ""), http.StatusOK},
	} {
		require.Equal(t, tc.status, f.call(f.admin, tc.method, tc.path, "").Code, "%s %s", tc.method, tc.path)
	}
}

func TestOrgs_MemberListsOnlyOwnOrgs(t *testing.T) {
	f := newAuthzFixture(t)
	member := f.member(t, "list@example.test", "chat.use")
	other := f.seedOrg(t, "Charlie org", "ready")
	f.join(t, other, member, "list@example.test", "chat.use")
	gone := f.seedOrg(t, "Delta org", "ready")
	f.join(t, gone, member, "list@example.test", "chat.use")
	_, err := f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '30 days' WHERE id = $1`, gone)
	require.NoError(t, err)

	names := func(rec *httptest.ResponseRecorder) []string {
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var out []string
		for _, item := range listOf(t, rec) {
			out = append(out, item.(map[string]any)["name"].(string))
		}
		return out
	}
	require.Equal(t, []string{"Alpha org", "Charlie org"}, names(f.call(member, http.MethodGet, "/api/v1/orgs", "")), "not Bravo (no membership), not Delta (deleted)")
	require.Equal(t, []string{"Alpha org", "Bravo org", "Charlie org"}, names(f.call(f.admin, http.MethodGet, "/api/v1/orgs", "")), "the admin sees all live orgs as before")

	first := f.call(member, http.MethodGet, "/api/v1/orgs?limit=1", "")
	require.Equal(t, []string{"Alpha org"}, names(first))
	var page struct {
		Meta struct {
			Page struct {
				Cursor *string `json:"cursor"`
			} `json:"page"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(first.Body.Bytes(), &page))
	require.NotNil(t, page.Meta.Page.Cursor)
	require.Equal(t, []string{"Charlie org"}, names(f.call(member, http.MethodGet, "/api/v1/orgs?limit=1&cursor="+*page.Meta.Page.Cursor, "")))
	require.Equal(t, []string{"Charlie org"}, names(f.call(member, http.MethodGet, "/api/v1/orgs?q=charl", "")))
	require.Empty(t, names(f.call(member, http.MethodGet, "/api/v1/orgs?q=bravo", "")), "search never reaches a foreign org")
	require.Equal(t, http.StatusForbidden, f.call(member, http.MethodGet, "/api/v1/orgs?deleted=true", "").Code, "the deleted view is the operator's")
}

func TestMe_ReturnsKindAndMemberships(t *testing.T) {
	f := newAuthzFixture(t)
	member := f.member(t, "me@example.test", "agents.update", "chat.use")
	gone := f.seedOrg(t, "Gone org", "ready")
	f.join(t, gone, member, "me@example.test", "chat.use")
	_, err := f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '30 days' WHERE id = $1`, gone)
	require.NoError(t, err)

	rec := f.call(member, http.MethodGet, "/api/v1/auth/me", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body struct {
		Data struct {
			Kind        string `json:"kind"`
			Memberships []struct {
				OrgID       string   `json:"orgId"`
				Permissions []string `json:"permissions"`
			} `json:"memberships"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "member", body.Data.Kind)
	require.Len(t, body.Data.Memberships, 1, "a deleted org is not listed")
	require.Equal(t, f.orgA, body.Data.Memberships[0].OrgID)
	require.Equal(t, []string{"agents.read", "agents.update", "chat.use", "knowledge_bases.read", "tools.read"}, body.Data.Memberships[0].Permissions, "normalized and sorted")
	require.NotContains(t, rec.Body.String(), "passwordHash")

	rec = f.call(f.admin, http.MethodGet, "/api/v1/auth/me", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"kind":"platform_admin"`)
	require.Contains(t, rec.Body.String(), `"memberships":[]`, "an empty list, never null")
}

// Plan D6: the audit actor is the signed-in user; system work keeps its constants.
func TestAudit_ActorFromSession(t *testing.T) {
	f := newAuthzFixture(t)
	delegate := f.member(t, "delegate@example.test", "members.create", "chat.use")

	require.Equal(t, http.StatusCreated, f.call(f.admin, http.MethodPost, f.orgPath(f.orgA, "/members"), `{"email":"one@example.test","permissions":["chat.use"]}`).Code)
	require.Equal(t, http.StatusCreated, f.call(delegate, http.MethodPost, f.orgPath(f.orgA, "/members"), `{"email":"two@example.test","permissions":["chat.use"]}`).Code)

	rows, err := f.pool.Query(context.Background(), `SELECT actor, metadata->>'email' FROM audit_events WHERE tenant_id = $1 AND action = 'member.invite'`, f.orgA)
	require.NoError(t, err)
	defer rows.Close()
	actors := 0
	seen := map[string]bool{}
	for rows.Next() {
		var actor string
		var email *string
		require.NoError(t, rows.Scan(&actor, &email))
		seen[actor] = true
		actors++
	}
	require.NoError(t, rows.Err())
	require.Equal(t, 2, actors)
	require.True(t, seen["user:"+f.admin.String()], "the admin's invite names the admin")
	require.True(t, seen["user:"+delegate.String()], "the delegate's invite names the delegate")
	require.False(t, seen["owner"], "no fixed constant for a signed-in actor")
}
