package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	authrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	membercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/controller"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	memberrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/repository"
	memberservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/actor"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	platformjobs "github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	membersOrg      = "org-members"
	membersInviteTT = 14 * 24 * time.Hour
)

// fakePrincipals stands in for the request principal (B3): the test picks who is acting.
type fakePrincipals struct{ current membermodel.Principal }

func (f *fakePrincipals) Principal(context.Context) (membermodel.Principal, error) {
	return f.current, nil
}

type membersFixture struct {
	pool    *pgxpool.Pool
	ctx     context.Context
	svc     memberservice.MemberService
	repo    memberrepository.MemberRepo
	actor   *fakePrincipals
	admin   uuid.UUID
	adminEm string
	now     time.Time
	router  *gin.Engine
}

func newMembersFixture(t *testing.T, mailEnabled bool) *membersFixture {
	t.Helper()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, membersOrg)
	// The controller reads the wall clock for a member's status, so the service's clock must start at it: a fixed
	// date turns every invitation "expired" one InviteTTL later.
	f := &membersFixture{pool: pool, ctx: tenant.WithID(context.Background(), membersOrg), now: time.Now().UTC().Truncate(time.Second),
		adminEm: "owner@example.test", repo: memberrepository.NewMemberRepo(pool)}
	f.admin = seedUser(t, pool, f.adminEm)
	f.actor = &fakePrincipals{current: membermodel.Principal{UserID: f.admin, Kind: authmodel.KindPlatformAdmin}}
	f.svc = memberservice.NewMemberService(memberservice.MemberServiceParams{
		DB: pool, Tx: postgres.NewTransactor(pool), NewRepo: memberrepository.NewMemberRepo, Users: authrepository.NewUserRepo(pool),
		Principals: f.actor, Audit: audit.NewWriter(), Enqueue: platformjobs.EnqueueOutbox, MailEnabled: mailEnabled,
		Members: config.MembersConfig{InviteTTL: membersInviteTT}, Now: func() time.Time { return f.now },
	})
	router := httpx.NewRouter(nil)
	router.Use(func(ctx *gin.Context) { // stands in for RequireOrg
		ctx.Request = ctx.Request.WithContext(tenant.WithID(ctx.Request.Context(), ctx.Param("orgId")))
		ctx.Next()
	})
	c := membercontroller.NewMemberController(f.svc, testMaxBodyBytes, pagination.Limits{Default: 2, Max: 100}, func() time.Time { return f.now })
	router.GET(membercontroller.CollectionPath, c.HandleListMembers)
	router.POST(membercontroller.CollectionPath, c.HandleInviteMember)
	router.PATCH(membercontroller.ItemPath, c.HandleUpdateMember)
	router.DELETE(membercontroller.ItemPath, c.HandleDeleteMember)
	router.POST(membercontroller.ResendPath, c.HandleResendMember)
	f.router = router
	return f
}

func perms(t *testing.T, codes ...string) permission.Set {
	t.Helper()
	set, err := permission.Normalize(codes)
	require.NoError(t, err)
	return set
}

// seedActiveMember inserts a member user and an active membership of the fixture org with exactly the given permissions.
func (f *membersFixture) seedActiveMember(t *testing.T, email string, set permission.Set) (memberrepository.MemberRepo, membermodel.Member) {
	t.Helper()
	user, err := authrepository.NewUserRepo(f.pool).InsertMember(tenant.WithID(f.ctx, tenant.PlatformID), email, "Name of "+email, "sub-"+email)
	require.NoError(t, err)
	return f.activate(t, membersOrg, user.ID, email, set)
}

func (f *membersFixture) activate(t *testing.T, org string, userID uuid.UUID, email string, set permission.Set) (memberrepository.MemberRepo, membermodel.Member) {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `INSERT INTO org_members (tenant_id, email, user_id, permissions, status, invited_by, invite_expires_at, joined_at, email_status)
		VALUES ($1, $2, $3, $4, 'active', $5, now() + interval '1 day', now(), 'sent') RETURNING id`, org, email, userID, set.Strings(), f.admin).Scan(&id))
	member, err := f.repo.Get(tenant.WithID(context.Background(), org), id)
	require.NoError(t, err)
	return f.repo, member
}

func (f *membersFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func (f *membersFixture) memberRows(t *testing.T) int {
	return f.count(t, `SELECT count(*) FROM org_members WHERE tenant_id = $1`, membersOrg)
}

func (f *membersFixture) outboxRows(t *testing.T) int {
	return f.count(t, `SELECT count(*) FROM outbox WHERE topic = $1`, membermodel.StreamInviteEmail)
}

func (f *membersFixture) auditRows(t *testing.T) int {
	return f.count(t, `SELECT count(*) FROM audit_events WHERE tenant_id = $1 AND target_type = 'member'`, membersOrg)
}

func TestMembers_InviteNormalizesEmailAndPermissions(t *testing.T) {
	f := newMembersFixture(t, true)
	member, err := f.svc.Invite(f.ctx, "  Jane.Doe@Example.COM ", []string{"agents.update", "chat.use"}, "en")
	require.NoError(t, err)
	require.Equal(t, "jane.doe@example.com", member.Email)
	// agents.update brings agents.read, knowledge_bases.read and tools.read; chat.use brings agents.read.
	require.Equal(t, []string{"agents.read", "agents.update", "chat.use", "knowledge_bases.read", "tools.read"}, member.Permissions.Strings())
	require.Equal(t, membermodel.StatusInvited, member.Status)
	require.Equal(t, membermodel.EmailPending, member.EmailStatus)
	require.Equal(t, f.admin, member.InvitedBy)
	require.Nil(t, member.UserID)
	require.WithinDuration(t, f.now.Add(membersInviteTT), member.InviteExpiresAt, time.Second)

	var email, status string
	var stored []string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT email, status, permissions FROM org_members WHERE id = $1 AND tenant_id = $2`, member.ID, membersOrg).Scan(&email, &status, &stored))
	require.Equal(t, "jane.doe@example.com", email)
	require.Equal(t, member.Permissions.Strings(), stored)

	// The job carries ids only: no address, no org name.
	var payload string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT payload::text FROM outbox WHERE topic = $1 AND tenant_id = $2`, membermodel.StreamInviteEmail, membersOrg).Scan(&payload))
	require.JSONEq(t, `{"memberId":"`+member.ID.String()+`","locale":"en"}`, payload)

	for name, input := range map[string]struct {
		email string
		perms []string
		field string
	}{
		"bare word":        {"jane", []string{"chat.use"}, "email"},
		"display name":     {"Jane <jane@example.com>", []string{"chat.use"}, "email"},
		"empty":            {"  ", []string{"chat.use"}, "email"},
		"unknown code":     {"x@example.com", []string{"agents.fly"}, "permissions"},
		"platform code":    {"x@example.com", []string{"providers.read"}, "permissions"},
		"too long address": {strings.Repeat("a", 250) + "@example.com", []string{"chat.use"}, "email"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.svc.Invite(f.ctx, input.email, input.perms, "vi")
			require.ErrorIs(t, err, errors.ErrValidationFailed)
			var app *errors.AppError
			require.ErrorAs(t, err, &app)
			require.Contains(t, jsonOf(t, app.Details), input.field)
		})
	}
	require.Equal(t, 1, f.memberRows(t), "a refused invite writes nothing")
	require.Equal(t, 1, f.outboxRows(t))
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

func TestMembers_InviteDuplicateIsConflict(t *testing.T) {
	f := newMembersFixture(t, true)
	_, err := f.svc.Invite(f.ctx, "dup@example.com", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	_, err = f.svc.Invite(f.ctx, " DUP@example.com", []string{"agents.read"}, "vi")
	require.ErrorIs(t, err, errors.ErrMemberAlreadyExists)
	require.Equal(t, 1, f.memberRows(t))
	require.Equal(t, 1, f.outboxRows(t), "the refused invite queued no second email")
	require.Equal(t, 1, f.auditRows(t))

	// The same email in another org is a separate membership.
	seedReadyOrg(t, f.pool, "org-other")
	_, err = f.svc.Invite(tenant.WithID(context.Background(), "org-other"), "dup@example.com", []string{"chat.use"}, "vi")
	require.NoError(t, err)
}

func TestMembers_InviteAdminEmailRefused(t *testing.T) {
	f := newMembersFixture(t, true)
	_, err := f.svc.Invite(f.ctx, "  OWNER@example.test ", []string{"chat.use"}, "vi")
	require.ErrorIs(t, err, errors.ErrMemberIsPlatformAdmin)
	require.Zero(t, f.memberRows(t))
	require.Zero(t, f.outboxRows(t))
	require.Zero(t, f.auditRows(t))

	// A member user of another org is no admin: inviting them here is fine.
	_, err = authrepository.NewUserRepo(f.pool).InsertMember(tenant.WithID(f.ctx, tenant.PlatformID), "other@example.test", "Other", "")
	require.NoError(t, err)
	_, err = f.svc.Invite(f.ctx, "other@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
}

func TestMembers_DelegationRules(t *testing.T) {
	f := newMembersFixture(t, true)
	ownSet := perms(t, "chat.use", "members.read", "members.create", "members.update", "members.delete", "agents.read")
	actorUser, err := authrepository.NewUserRepo(f.pool).InsertMember(tenant.WithID(f.ctx, tenant.PlatformID), "delegate@example.test", "Delegate", "sub-delegate")
	require.NoError(t, err)
	_, actorRow := f.activate(t, membersOrg, actorUser.ID, "delegate@example.test", ownSet)
	_, subsetRow := f.seedActiveMember(t, "subset@example.test", perms(t, "chat.use"))
	_, supersetRow := f.seedActiveMember(t, "superset@example.test", perms(t, "chat.use", "agents.update"))
	f.actor.current = membermodel.Principal{UserID: actorUser.ID, Kind: authmodel.KindMember, Permissions: ownSet}
	baselineAudit := f.auditRows(t)

	stored := func(id uuid.UUID) []string {
		m, err := f.repo.Get(f.ctx, id)
		require.NoError(t, err)
		return m.Permissions.Strings()
	}
	t.Run("grant beyond own is refused", func(t *testing.T) {
		_, err := f.svc.Invite(f.ctx, "new@example.test", []string{"agents.update"}, "vi")
		require.ErrorIs(t, err, errors.ErrForbidden)
		_, err = f.svc.UpdatePermissions(f.ctx, subsetRow.ID, []string{"chat.use", "tools.create"})
		require.ErrorIs(t, err, errors.ErrForbidden)
		require.Equal(t, subsetRow.Permissions.Strings(), stored(subsetRow.ID))
	})
	t.Run("editing a holder of more is refused", func(t *testing.T) {
		_, err := f.svc.UpdatePermissions(f.ctx, supersetRow.ID, []string{"chat.use"})
		require.ErrorIs(t, err, errors.ErrForbidden)
		require.Equal(t, supersetRow.Permissions.Strings(), stored(supersetRow.ID))
		require.ErrorIs(t, f.svc.Remove(f.ctx, supersetRow.ID), errors.ErrForbidden)
		_, err = f.repo.Get(f.ctx, supersetRow.ID)
		require.NoError(t, err, "nothing was removed")
	})
	t.Run("editing or removing yourself is refused", func(t *testing.T) {
		_, err := f.svc.UpdatePermissions(f.ctx, actorRow.ID, []string{"chat.use"})
		require.ErrorIs(t, err, errors.ErrForbidden)
		require.ErrorIs(t, f.svc.Remove(f.ctx, actorRow.ID), errors.ErrForbidden)
		require.Equal(t, ownSet.Strings(), stored(actorRow.ID))
	})
	t.Run("a member without the group action is refused", func(t *testing.T) {
		weak := f.actor.current
		weak.Permissions = perms(t, "members.read")
		f.actor.current = weak
		_, err := f.svc.Invite(f.ctx, "weak@example.test", []string{"chat.use"}, "vi")
		require.ErrorIs(t, err, errors.ErrForbidden)
		_, err = f.svc.List(f.ctx, "", pagination.Params{Limit: 10})
		require.NoError(t, err, "members.read is enough to list")
		weak.Permissions = perms(t, "chat.use")
		f.actor.current = weak
		_, err = f.svc.List(f.ctx, "", pagination.Params{Limit: 10})
		require.ErrorIs(t, err, errors.ErrForbidden)
		f.actor.current.Permissions = ownSet
	})
	require.Equal(t, baselineAudit, f.auditRows(t), "a refusal writes no audit row")

	t.Run("allowed within the actor's own permissions", func(t *testing.T) {
		invited, err := f.svc.Invite(f.ctx, "ok@example.test", []string{"chat.use"}, "vi")
		require.NoError(t, err)
		require.Equal(t, actorUser.ID, invited.InvitedBy)
		updated, err := f.svc.UpdatePermissions(f.ctx, subsetRow.ID, []string{"agents.read", "members.read"})
		require.NoError(t, err)
		require.Equal(t, []string{"agents.read", "members.read"}, updated.Permissions.Strings())
		require.NoError(t, f.svc.Remove(f.ctx, subsetRow.ID))
	})
	t.Run("the platform admin bypasses every rule", func(t *testing.T) {
		f.actor.current = membermodel.Principal{UserID: f.admin, Kind: authmodel.KindPlatformAdmin}
		updated, err := f.svc.UpdatePermissions(f.ctx, supersetRow.ID, []string{"tools.delete", "usage.read"})
		require.NoError(t, err)
		require.Contains(t, updated.Permissions.Strings(), "tools.read")
		_, err = f.svc.UpdatePermissions(f.ctx, actorRow.ID, []string{"chat.use"})
		require.NoError(t, err)
		require.NoError(t, f.svc.Remove(f.ctx, supersetRow.ID))
	})
}

func TestMembers_RemovingLastOrgDeletesSessions(t *testing.T) {
	f := newMembersFixture(t, true)
	seedReadyOrg(t, f.pool, "org-second")
	platformCtx := tenant.WithID(f.ctx, tenant.PlatformID)
	user, err := authrepository.NewUserRepo(f.pool).InsertMember(platformCtx, "two@example.test", "Two Orgs", "google-sub-two")
	require.NoError(t, err)
	_, first := f.activate(t, membersOrg, user.ID, "two@example.test", perms(t, "chat.use"))
	_, second := f.activate(t, "org-second", user.ID, "two@example.test", perms(t, "chat.use"))
	_, err = f.pool.Exec(context.Background(), `INSERT INTO sessions (tenant_id, user_id, token_hash, csrf_token, expires_at) VALUES ('default', $1, $2, 'csrf', now() + interval '1 hour')`,
		user.ID, []byte("token-hash-of-the-member"))
	require.NoError(t, err)
	agent := seedAgent(t, f.pool, membersOrg, "history")
	_, err = f.pool.Exec(context.Background(), `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES ($1, $2, $3, $4)`, uuid.New(), membersOrg, agent, user.ID)
	require.NoError(t, err)

	sessions := func() int { return f.count(t, `SELECT count(*) FROM sessions WHERE user_id = $1`, user.ID) }
	sub := func() *string {
		var s *string
		require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT google_sub FROM users WHERE id = $1`, user.ID).Scan(&s))
		return s
	}

	require.NoError(t, f.svc.Remove(f.ctx, first.ID))
	require.Equal(t, 1, sessions(), "another org is left: the session lives")
	require.NotNil(t, sub())

	require.NoError(t, f.svc.Remove(tenant.WithID(context.Background(), "org-second"), second.ID))
	require.Zero(t, sessions(), "the last membership went: every session of the user ends")
	require.Nil(t, sub(), "the Google binding is freed, so a re-invite binds the next account")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM users WHERE id = $1`, user.ID), "the users row is never deleted")
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM conversations WHERE user_id = $1`, user.ID), "the member's conversations stay")

	// The removal that revoked says so in the audit trail.
	var revoked bool
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT (metadata->>'sessionsRevoked')::boolean FROM audit_events WHERE action = 'member.remove' AND tenant_id = 'org-second'`).Scan(&revoked))
	require.True(t, revoked)

	// Removing a pending invitation touches no user.
	invited, err := f.svc.Invite(f.ctx, "pending@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	require.NoError(t, f.svc.Remove(f.ctx, invited.ID))
	require.ErrorIs(t, f.svc.Remove(f.ctx, invited.ID), errors.ErrMemberNotFound)
}

func TestMembers_ResendRenewsExpiryAndEnqueues(t *testing.T) {
	f := newMembersFixture(t, true)
	invited, err := f.svc.Invite(f.ctx, "late@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), `UPDATE org_members SET email_status = 'failed' WHERE id = $1`, invited.ID)
	require.NoError(t, err)

	f.now = f.now.Add(membersInviteTT + time.Hour)
	expired, err := f.repo.Get(f.ctx, invited.ID)
	require.NoError(t, err)
	require.Equal(t, membermodel.StatusExpired, expired.EffectiveStatus(f.now))

	renewed, err := f.svc.Resend(f.ctx, invited.ID, "en")
	require.NoError(t, err)
	require.WithinDuration(t, f.now.Add(membersInviteTT), renewed.InviteExpiresAt, time.Second)
	require.Equal(t, membermodel.StatusInvited, renewed.EffectiveStatus(f.now))
	require.Equal(t, membermodel.EmailPending, renewed.EmailStatus)
	require.Equal(t, 2, f.outboxRows(t))
	var payload string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT payload::text FROM outbox WHERE topic = $1 ORDER BY created_at DESC LIMIT 1`, membermodel.StreamInviteEmail).Scan(&payload))
	require.JSONEq(t, `{"memberId":"`+invited.ID.String()+`","locale":"en"}`, payload)

	_, active := f.seedActiveMember(t, "joined@example.test", perms(t, "chat.use"))
	_, err = f.svc.Resend(f.ctx, active.ID, "vi")
	require.ErrorIs(t, err, errors.ErrMemberAlreadyExists, "a member who already signed in has nothing to resend")
	_, err = f.svc.Resend(f.ctx, uuid.New(), "vi")
	require.ErrorIs(t, err, errors.ErrMemberNotFound)
	require.Equal(t, 2, f.outboxRows(t))
}

func TestMembers_NotConfiguredMailSkipsOutbox(t *testing.T) {
	f := newMembersFixture(t, false)
	member, err := f.svc.Invite(f.ctx, "nomail@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	require.Equal(t, membermodel.EmailNotConfigured, member.EmailStatus)
	renewed, err := f.svc.Resend(f.ctx, member.ID, "vi")
	require.NoError(t, err)
	require.Equal(t, membermodel.EmailNotConfigured, renewed.EmailStatus)
	require.Zero(t, f.outboxRows(t), "no mailer, no job")
	require.Equal(t, 2, f.auditRows(t), "the invite and the resend are still audited")
}

func TestMembers_EveryMutationWritesAnAuditRow(t *testing.T) {
	f := newMembersFixture(t, true)
	// RequireSession puts the signed-in user in ctx; the audit rows then name that user (plan D6).
	ctx := actor.WithActor(f.ctx, actor.UserPrefix+f.admin.String())
	member, err := f.svc.Invite(ctx, "audit@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	_, err = f.svc.UpdatePermissions(ctx, member.ID, []string{"agents.read"})
	require.NoError(t, err)
	_, err = f.svc.Resend(ctx, member.ID, "vi")
	require.NoError(t, err)
	require.NoError(t, f.svc.Remove(ctx, member.ID))

	rows, err := f.pool.Query(context.Background(), `SELECT actor, action, target_id, metadata::text FROM audit_events WHERE tenant_id = $1 AND target_type = 'member' `, membersOrg)
	require.NoError(t, err)
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var who, action, target, metadata string
		require.NoError(t, rows.Scan(&who, &action, &target, &metadata))
		require.Equal(t, "user:"+f.admin.String(), who, "the audit actor is the signed-in user, not a constant")
		require.Equal(t, member.ID.String(), target)
		actions = append(actions, action)
	}
	require.NoError(t, rows.Err())
	require.ElementsMatch(t, []string{"member.invite", "member.permissions_update", "member.invite_resend", "member.remove"}, actions)
}

func TestMembers_ListPagesAndSearches(t *testing.T) {
	f := newMembersFixture(t, true)
	for _, email := range []string{"c@example.test", "a@example.test", "b@other.test"} {
		_, err := f.svc.Invite(f.ctx, email, []string{"chat.use"}, "vi")
		require.NoError(t, err)
	}
	seedReadyOrg(t, f.pool, "org-elsewhere")
	_, err := f.svc.Invite(tenant.WithID(context.Background(), "org-elsewhere"), "z@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	f.seedActiveMember(t, "d@example.test", perms(t, "chat.use"))

	first, err := f.svc.List(f.ctx, "", pagination.Params{Limit: 2})
	require.NoError(t, err)
	require.Equal(t, []string{"a@example.test", "b@other.test"}, emailsOf(first.Items))
	require.NotEmpty(t, first.NextCursor)
	second, err := f.svc.List(f.ctx, "", pagination.Params{Limit: 2, Cursor: first.NextCursor})
	require.NoError(t, err)
	require.Equal(t, []string{"c@example.test", "d@example.test"}, emailsOf(second.Items))
	require.Empty(t, second.NextCursor, "another org's member never shows")

	found, err := f.svc.List(f.ctx, "OTHER", pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []string{"b@other.test"}, emailsOf(found.Items))
	byName, err := f.svc.List(f.ctx, "Name of d@", pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, []string{"d@example.test"}, emailsOf(byName.Items), "the display name comes from the bound user")
	literal, err := f.svc.List(f.ctx, "%", pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, literal.Items, "LIKE wildcards in q are literal")
}

func emailsOf(members []membermodel.Member) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, m.Email)
	}
	return out
}

func TestMembers_CrossTenantReadsAndActivation(t *testing.T) {
	f := newMembersFixture(t, true)
	seedReadyOrg(t, f.pool, "org-b")
	seedReadyOrg(t, f.pool, "org-deleted")
	for _, org := range []string{membersOrg, "org-b", "org-deleted"} {
		_, err := f.svc.Invite(tenant.WithID(context.Background(), org), "multi@example.test", []string{"chat.use"}, "vi")
		require.NoError(t, err)
	}
	// An expired invite is found but not activated.
	_, err := f.pool.Exec(context.Background(), `UPDATE org_members SET invite_expires_at = $2 WHERE tenant_id = 'org-b' AND email = $1`, "multi@example.test", f.now.Add(-time.Hour))
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '1 day' WHERE id = 'org-deleted'`)
	require.NoError(t, err)

	system := context.Background()
	invites, err := f.repo.FindInvitesAcrossTenants(system, "multi@example.test")
	require.NoError(t, err)
	require.Len(t, invites, 2, "the soft-deleted org's invitation is hidden")
	require.Equal(t, []string{"org-b", membersOrg}, []string{invites[0].OrgID, invites[1].OrgID}, "ordered by org name")
	require.Equal(t, membermodel.StatusExpired, invites[0].EffectiveStatus(f.now))

	user, err := authrepository.NewUserRepo(f.pool).InsertMember(tenant.WithID(system, tenant.PlatformID), "multi@example.test", "Multi", "sub-multi")
	require.NoError(t, err)
	activated, err := f.repo.ActivateInvitesAcrossTenants(system, "multi@example.test", user.ID, f.now)
	require.NoError(t, err)
	require.Equal(t, 1, activated, "only the unexpired invitation of a live org")
	memberships, err := f.repo.FindMembershipsAcrossTenants(system, user.ID)
	require.NoError(t, err)
	require.Len(t, memberships, 1)
	require.Equal(t, membersOrg, memberships[0].OrgID)
	require.Equal(t, "Multi", memberships[0].DisplayName)
	require.NotNil(t, memberships[0].JoinedAt)
	count, err := f.repo.CountMembershipsAcrossTenants(system, user.ID)
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

// The deletion fence is the database's last line: RequireOrg answers ORG_DELETING first over HTTP, and a write that
// still reaches the table raises ORG_DELETING there (surfacing as INTERNAL_ERROR with that cause, like every tenant table).
func TestMembers_SoftDeletedOrgRefusesWrites(t *testing.T) {
	f := newMembersFixture(t, true)
	member, err := f.svc.Invite(f.ctx, "fenced@example.test", []string{"chat.use"}, "vi")
	require.NoError(t, err)
	_, err = f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '1 day' WHERE id = $1`, membersOrg)
	require.NoError(t, err)
	_, err = f.svc.Invite(f.ctx, "late@example.test", []string{"chat.use"}, "vi")
	require.ErrorContains(t, err, "ORG_DELETING")
	_, err = f.svc.UpdatePermissions(f.ctx, member.ID, []string{"agents.read"})
	require.ErrorContains(t, err, "ORG_DELETING")
	require.Equal(t, 1, f.memberRows(t), "nothing was written")
}

func TestMembers_HTTPSurface(t *testing.T) {
	f := newMembersFixture(t, true)
	base := "/api/v1/orgs/" + membersOrg + "/members"

	res := send(f.router, http.MethodPost, base, `{"email":"Http@Example.test","permissions":["agents.update"]}`, nil)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	body := dataOf(t, res)
	id := body["id"].(string)
	require.Equal(t, "http@example.test", body["email"])
	require.Equal(t, "invited", body["status"])
	require.Equal(t, "pending", body["emailStatus"])
	require.NotContains(t, res.Body.String(), "password")

	res = send(f.router, http.MethodPost, base, `{"email":"http@example.test","permissions":[]}`, nil)
	require.Equal(t, http.StatusConflict, res.Code)
	require.Equal(t, "MEMBER_ALREADY_EXISTS", errorOf(t, res)["code"])
	res = send(f.router, http.MethodPost, base, `{"email":"owner@example.test","permissions":[]}`, nil)
	require.Equal(t, http.StatusConflict, res.Code)
	require.Equal(t, "MEMBER_IS_PLATFORM_ADMIN", errorOf(t, res)["code"])
	res = send(f.router, http.MethodPost, base, `{"email":"nope@example.test"}`, nil)
	require.Equal(t, http.StatusBadRequest, res.Code, "permissions must be present")
	res = send(f.router, http.MethodPatch, base+"/not-a-uuid", `{"permissions":[]}`, nil)
	require.Equal(t, http.StatusNotFound, res.Code)
	require.Equal(t, "MEMBER_NOT_FOUND", errorOf(t, res)["code"])

	res = send(f.router, http.MethodPatch, base+"/"+id, `{"permissions":["chat.use"]}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, []any{"agents.read", "chat.use"}, dataOf(t, res)["permissions"])
	res = send(f.router, http.MethodPatch, base+"/"+id, `{}`, nil)
	require.Equal(t, http.StatusBadRequest, res.Code)

	res = send(f.router, http.MethodGet, base+"?q=http", "", nil)
	require.Equal(t, http.StatusOK, res.Code)
	res = send(f.router, http.MethodPost, base+"/"+id+"/resend", "", nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	res = send(f.router, http.MethodPost, base+"/"+id+"/resend", `{"locale":"en"}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	res = send(f.router, http.MethodDelete, base+"/"+id, "", nil)
	require.Equal(t, http.StatusNoContent, res.Code)
	res = send(f.router, http.MethodDelete, base+"/"+id, "", nil)
	require.Equal(t, http.StatusNotFound, res.Code)

	f.actor.current = membermodel.Principal{UserID: uuid.New(), Kind: authmodel.KindMember, Permissions: perms(t, "chat.use")}
	res = send(f.router, http.MethodGet, base, "", nil)
	require.Equal(t, http.StatusForbidden, res.Code)
	require.Equal(t, "FORBIDDEN", errorOf(t, res)["code"])
}
