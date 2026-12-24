package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"
	attachmentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	attachmentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	convcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/controller"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	inspectorcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	inspectorservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/service"
	membermiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/middleware"
	membermodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/membership/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/permission"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
)

const (
	headerTestKind  = "X-Test-Kind"
	headerTestPerms = "X-Test-Perms"
	rbacOrgPath     = "/api/v1/orgs/" + testOrgID
)

// rbacFixture is the chat API (real chat, stop and steer routes) with the read routes of conversations, the inspector
// and attachments mounted beside it, as cmd/core/routes.go does. A header-driven stub stands in for RequireMember: it
// makes the principal (the admin, or a member holding exactly the named codes) that the services read through
// membermiddleware.ContextPrincipalReader. The fixture's own user is a platform admin, as seedUser makes them.
type rbacFixture struct {
	*chatHTTPFixture
	admin   uuid.UUID
	attach  *attachmentRagx
	members map[string]uuid.UUID
}

func newRBACFixture(t *testing.T) *rbacFixture {
	t.Helper()
	f := &rbacFixture{chatHTTPFixture: newChatHTTPFixture(t, chatHTTPOptions{noWorker: true}), members: map[string]uuid.UUID{}}
	f.admin = f.user
	f.attach = newAttachmentRagx(map[uuid.UUID]string{})
	f.ragx.setResponder(f.attach.handler())
	pool := f.pool
	f.router.Use(principalStub)

	paging := config.ConversationConfig{PageDefaultLimit: 20, PageMaxLimit: 50}
	principals := membermiddleware.ContextPrincipalReader{}
	conversations := convservice.NewConversationService(pool, convrepository.NewConversationRepo(), convrepository.NewMessageRepo(), convrepository.NewRunRepo(),
		agentrepository.NewAgentRepo(), f.ragx.caller(t, f.logs), paging, principals, logger(t, f.logs))
	mountConversationsForTest(f.router, convcontroller.NewConversationController(conversations, paging, testMaxBodyBytes))

	inspector := inspectorservice.NewInspectorService(pool, convrepository.NewRunRepo(), convrepository.NewConversationRepo(), usagerepository.NewUsageRepo(), principals, "")
	f.router.GET(inspectorcontroller.RoutePath, inspectorcontroller.NewInspectorController(inspector).HandleInspectRun)

	attachments := attachmentservice.NewAttachmentService(attachmentservice.Deps{
		DB: pool, Tx: postgres.NewTransactor(pool), Repo: attachmentrepository.NewAttachmentRepo(), Ragx: f.ragx.caller(t, f.logs),
		Audit: audit.NewWriter(), Config: attachmentTestConfig(), Log: logger(t, f.logs), Principals: principals,
	})
	c := attachmentcontroller.NewAttachmentController(attachments, pagination.Limits{Default: 50, Max: 100}, testMaxBodyBytes, nil, 0)
	f.router.POST(attachmentcontroller.CollectionPath, c.HandlePresign)
	f.router.GET(attachmentcontroller.CollectionPath, c.HandleList)
	f.router.GET(attachmentcontroller.ImagePath, c.HandleImage)
	f.router.GET(attachmentcontroller.ContentPath, c.HandleContent)
	f.router.GET(attachmentcontroller.ItemPath, c.HandleGet)
	f.router.POST(attachmentcontroller.SaveToKBPath, c.HandleSaveToKB)
	return f
}

// principalStub replaces RequireMember: X-Test-Kind names the account kind and X-Test-Perms the member's codes.
func principalStub(c *gin.Context) {
	kind := c.GetHeader(headerTestKind)
	if kind == "" {
		c.Next()
		return
	}
	user, _ := authmiddleware.UserFromContext(c.Request.Context())
	user.Kind = authmodel.Kind(kind)
	principal := membermodel.Principal{UserID: user.ID, Kind: user.Kind, OrgID: testOrgID}
	if codes := c.GetHeader(headerTestPerms); codes != "" {
		set, err := permission.Normalize(strings.Split(codes, ","))
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		principal.Permissions = set
	}
	ctx := authmiddleware.WithUser(c.Request.Context(), user)
	c.Request = c.Request.WithContext(membermiddleware.WithPrincipal(ctx, principal))
	c.Next()
}

// seedMemberUser inserts a member account (no password) and returns its id.
func seedMemberUser(t *testing.T, pool *pgxpool.Pool, email, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, pool.QueryRow(context.Background(),
		`INSERT INTO users (tenant_id, email, display_name, kind) VALUES ('default', $1, $2, 'member') RETURNING id`, email, name).Scan(&id))
	return id
}

// member registers a member user under a short name.
func (f *rbacFixture) member(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := seedMemberUser(t, f.pool, name+"@test.local", "Member "+strings.ToUpper(name))
	f.members[name] = id
	return id
}

// as returns the headers of one caller: user is the account, codes are the member's permissions (none for the admin).
func as(user uuid.UUID, kind authmodel.Kind, codes ...permission.Code) map[string]string {
	joined := make([]string, 0, len(codes))
	for _, code := range codes {
		joined = append(joined, string(code))
	}
	return map[string]string{headerTestUser: user.String(), headerTestKind: string(kind), headerTestPerms: strings.Join(joined, ",")}
}

func (f *rbacFixture) asAdmin() map[string]string { return as(f.admin, authmodel.KindPlatformAdmin) }

func (f *rbacFixture) asMember(user uuid.UUID, codes ...permission.Code) map[string]string {
	return as(user, authmodel.KindMember, codes...)
}

// conversationOf creates a conversation with one message and one run for owner, who may be the admin or a member.
func (f *rbacFixture) conversationOf(t *testing.T, owner uuid.UUID, text string) (conversation, run uuid.UUID) {
	t.Helper()
	ctx := conversationContext(testOrgID, owner)
	conversation = uuid.New()
	_, _, err := f.store.EnsureConversation(ctx, conversation, f.agent, owner)
	require.NoError(t, err)
	started, _, err := f.store.BeginRun(ctx, submitInput(conversation, f.agent, "u-"+conversation.String(), text, "a-"+conversation.String()))
	require.NoError(t, err)
	return conversation, started.ID
}

// imageOf uploads one ready PNG into the conversation as its owner and returns the attachment id.
func (f *rbacFixture) imageOf(t *testing.T, owner uuid.UUID, conversation uuid.UUID, headers map[string]string) string {
	t.Helper()
	_ = owner
	res := send(f.router, http.MethodPost, fmt.Sprintf(rbacOrgPath+"/conversations/%s/attachments", conversation), `{"name":"ảnh.png","sizeBytes":5}`, headers)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	id := dataOf(t, res)["attachment"].(map[string]any)["id"].(string)
	f.attach.setStatus(id, "ready", "image")
	return id
}

func (f *rbacFixture) get(path string, headers map[string]string) (int, string) {
	res := send(f.router, http.MethodGet, rbacOrgPath+path, "", headers)
	return res.Code, res.Body.String()
}

// rbacErrorCode is the error code of a refused response, "" for a success.
func rbacErrorCode(t *testing.T, body string) string {
	t.Helper()
	if !strings.Contains(body, `"error"`) {
		return ""
	}
	return attachmentErrorCode(t, body)
}

// rbacData is the "data" object of a success body.
func rbacData(t *testing.T, body string) map[string]any {
	t.Helper()
	var parsed struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &parsed), body)
	return parsed.Data
}

func (f *rbacFixture) attachmentCallCount() int { return len(f.attachmentCalls()) }

func (f *rbacFixture) attachmentCalls() []ragxCall {
	var out []ragxCall
	for _, call := range f.ragx.calls() {
		if strings.HasPrefix(call.path, ragxAttachments) {
			out = append(out, call)
		}
	}
	return out
}

func TestConversations_MemberReadsOthersReadOnly(t *testing.T) {
	f := newRBACFixture(t)
	a, b, outsider := f.member(t, "a"), f.member(t, "b"), f.member(t, "c")
	conv, _ := f.conversationOf(t, a, "câu hỏi của A")
	headers := f.asMember(b, permission.ChatUse, permission.ConversationsRead)

	status, body := f.get("/conversations/"+conv.String(), headers)
	require.Equal(t, http.StatusOK, status, body)
	detail := rbacData(t, body)
	require.Equal(t, "platform", detail["source"])
	creator, ok := detail["createdBy"].(map[string]any)
	require.True(t, ok, "the detail names who created it: %s", body)
	require.Equal(t, a.String(), creator["userId"])
	require.Equal(t, "Member A", creator["displayName"])
	status, body = f.get("/conversations/"+conv.String()+"/messages", headers)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, "câu hỏi của A")

	status, _ = f.get("/conversations/"+conv.String(), f.asMember(outsider, permission.ChatUse))
	require.Equal(t, http.StatusNotFound, status, "without conversations.read a member sees only their own")

	res := send(f.router, http.MethodPatch, rbacOrgPath+"/conversations/"+conv.String(), `{"title":"stolen"}`, headers)
	require.Equal(t, http.StatusNotFound, res.Code, "reading is not writing: a rename of someone else's conversation")
	require.Equal(t, "CONVERSATION_NOT_FOUND", rbacErrorCode(t, res.Body.String()))

	before := countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conv)
	chat := f.post(context.Background(), t, fmt.Sprintf(chatPathFormat, testOrgID), f.submitBody(conv, "B écrit chez A"), headerTestUser, b.String())
	defer func() { _ = chat.Body.Close() }()
	require.Equal(t, http.StatusNotFound, chat.StatusCode, "chatting in a conversation the caller did not create")
	require.Equal(t, "CONVERSATION_NOT_FOUND", approvalErrorCode(t, chat))
	require.Equal(t, before, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conv), "nothing was written")
}

func TestConversations_AdminCannotChatInMembersConversation(t *testing.T) {
	f := newRBACFixture(t)
	a := f.member(t, "a")
	conv, _ := f.conversationOf(t, a, "câu hỏi của A")

	status, body := f.get("/conversations/"+conv.String(), f.asAdmin())
	require.Equal(t, http.StatusOK, status, "the admin reads everything: "+body)
	require.Equal(t, a.String(), rbacData(t, body)["createdBy"].(map[string]any)["userId"])

	before := countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conv)
	chat := f.post(context.Background(), t, fmt.Sprintf(chatPathFormat, testOrgID), f.submitBody(conv, "admin viết vào"), headerTestUser, f.admin.String())
	defer func() { _ = chat.Body.Close() }()
	require.Equal(t, http.StatusNotFound, chat.StatusCode)
	require.Equal(t, "CONVERSATION_NOT_FOUND", approvalErrorCode(t, chat))
	require.Equal(t, before, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conv))

	res := send(f.router, http.MethodPatch, rbacOrgPath+"/conversations/"+conv.String(), `{"title":"admin đổi tên"}`, f.asAdmin())
	require.Equal(t, http.StatusNotFound, res.Code, "not even a rename")
}

func TestConversations_StopSteerApproveOwnerOnly(t *testing.T) {
	f := newRBACFixture(t)
	a, b := f.member(t, "a"), f.member(t, "b")
	conv, runID := f.conversationOf(t, a, "đang chạy")

	for name, user := range map[string]uuid.UUID{"a reader with conversations.read": b, "the admin": f.admin} {
		stop := f.stop(t, runID.String(), headerTestUser, user.String())
		require.Equal(t, http.StatusNotFound, stop.StatusCode, name+" stops")
		_ = stop.Body.Close()
		// A steer for a run the caller does not own is RUN_NOT_ACTIVE, the answer for an unknown run too.
		steer := f.steer(t, runID.String(), "đổi hướng", headerTestUser, user.String())
		require.Equal(t, http.StatusConflict, steer.StatusCode, name+" steers")
		require.Equal(t, "RUN_NOT_ACTIVE", approvalErrorCode(t, steer))
		_ = steer.Body.Close()
	}
	stopped, err := f.bus.IsStopped(context.Background(), runID)
	require.NoError(t, err)
	require.False(t, stopped, "a refused stop never reaches the run")

	// Approving a parked call is the same ownership check: park A's run, then ask as B and as the admin.
	ctxA := conversationContext(testOrgID, a)
	run, err := f.store.RunStatus(ctxA, runID)
	require.NoError(t, err)
	lease := claim(t, f.store, ctxA, run)
	parked := run
	parked.Status = convmodel.RunStatusAwaitingApproval
	require.NoError(t, f.store.ParkRun(ctxA, lease, parked, assistantParts(run.AssistantMessageID, "approval-requested"), []byte(`{"version":1}`),
		[]approvalmodel.Approval{parkInput(run.ID, conv, "appr_1", "call_1")}))
	for name, user := range map[string]uuid.UUID{"a reader": b, "the admin": f.admin} {
		_, _, err := f.store.ParkedRun(conversationContext(testOrgID, user), conv, run.AssistantMessageID)
		require.Equal(t, errors.CodeConversationNotFound, errors.CodeOf(err), name+" approves")
	}
	_, _, err = f.store.ParkedRun(ctxA, conv, run.AssistantMessageID)
	require.NoError(t, err, "the creator still can")
}

// TestConversations_ListScopeFollowsPermission pins the one-list rule (owner decision 2026-12-06): the list is scoped by
// the caller's permissions alone. There is no owner parameter (a stale client may still send one: it changes nothing)
// and no 403 for any caller.
func TestConversations_ListScopeFollowsPermission(t *testing.T) {
	f := newRBACFixture(t)
	a, b, c := f.member(t, "a"), f.member(t, "b"), f.member(t, "c")
	own, _ := f.conversationOf(t, a, "của A")
	others, _ := f.conversationOf(t, c, "của C")
	adminConv, _ := f.conversationOf(t, f.admin, "của admin")
	widgetConv, mcpConv := f.seedPublicConversations(t)

	ids := func(headers map[string]string, query string) []string {
		t.Helper()
		res := send(f.router, http.MethodGet, rbacOrgPath+"/conversations"+query, "", headers)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var out []string
		for _, item := range listOf(t, res) {
			out = append(out, item.(map[string]any)["id"].(string))
		}
		return out
	}

	t.Run("a member without conversations.read lists only their own", func(t *testing.T) {
		noRead := f.asMember(a, permission.ChatUse)
		require.ElementsMatch(t, []string{own.String()}, ids(noRead, ""))
		for _, stale := range []string{"?owner=all", "?owner=me", "?owner=bogus"} {
			require.ElementsMatch(t, []string{own.String()}, ids(noRead, stale), "the retired owner parameter is ignored: "+stale)
		}
	})

	t.Run("a member holding no permission at all gets 200 and an empty list, never a refusal", func(t *testing.T) {
		// The route label is open to every org member (cmd/core pins it); the service then scopes the rows to the caller's own.
		none := f.member(t, "none")
		require.Empty(t, ids(f.asMember(none), ""))
	})

	t.Run("a member with conversations.read lists everything except the admin's", func(t *testing.T) {
		reader := f.asMember(b, permission.ChatUse, permission.ConversationsRead)
		all := ids(reader, "")
		require.ElementsMatch(t, []string{own.String(), others.String(), widgetConv.String(), mcpConv.String()}, all)
		require.NotContains(t, all, adminConv.String())
		require.ElementsMatch(t, all, ids(reader, "?owner=me"), "owner=me no longer narrows the list")

		res := send(f.router, http.MethodGet, rbacOrgPath+"/conversations?"+url.Values{"limit": {"50"}}.Encode(), "", reader)
		sources := map[string]any{}
		creators := map[string]any{}
		for _, item := range listOf(t, res) {
			row := item.(map[string]any)
			sources[row["id"].(string)] = row["source"]
			creators[row["id"].(string)] = row["createdBy"]
		}
		require.Equal(t, "platform", sources[own.String()])
		require.Equal(t, "widget", sources[widgetConv.String()])
		require.Equal(t, "mcp", sources[mcpConv.String()])
		require.Nil(t, creators[widgetConv.String()], "a widget conversation has no creating user")
		require.Nil(t, creators[mcpConv.String()], "an MCP conversation has no creating user")
		require.Equal(t, a.String(), creators[own.String()].(map[string]any)["userId"])
	})

	t.Run("the platform admin lists every conversation of the org", func(t *testing.T) {
		// The fixture itself starts one conversation for its admin user (f.conv), so the admin's list has it too.
		require.ElementsMatch(t, []string{own.String(), others.String(), adminConv.String(), f.conv.String(), widgetConv.String(), mcpConv.String()}, ids(f.asAdmin(), ""))
	})
}

// seedPublicConversations inserts one widget and one MCP conversation (no user owns them) for the Agent of the fixture.
func (f *rbacFixture) seedPublicConversations(t *testing.T) (widgetConv, mcpConv uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	widgetID, visitorID, mcpKeyID := uuid.NewString(), "vis_"+strings.ReplaceAll(uuid.NewString(), "-", "")[:22], uuid.NewString()
	require.NoError(t, insertWidget(t, ctx, f.pool, widgetID, testOrgID, f.agent.String(), "wk_rbac"))
	require.NoError(t, insertVisitor(t, ctx, f.pool, visitorID, testOrgID, widgetID))
	require.NoError(t, insertMCPKey(ctx, f.pool, mcpKeyID, testOrgID, f.agent.String(), "ci", `\x01`))
	widgetConv, mcpConv = uuid.New(), uuid.New()
	_, err := f.pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, channel, widget_id, visitor_id) VALUES ($1, $2, $3, 'widget', $4, $5)`,
		widgetConv, testOrgID, f.agent, widgetID, visitorID)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, channel, mcp_key_id) VALUES ($1, $2, $3, 'mcp', $4)`,
		mcpConv, testOrgID, f.agent, mcpKeyID)
	require.NoError(t, err)
	return widgetConv, mcpConv
}

func TestConversations_DeleteOthersNeedsDelete(t *testing.T) {
	f := newRBACFixture(t)
	a, b := f.member(t, "a"), f.member(t, "b")
	deletable := func(owner uuid.UUID) uuid.UUID { c, _ := f.conversationOf(t, owner, "x"); return c }
	exists := func(id uuid.UUID) bool {
		return countRows(t, f.pool, `SELECT count(*) FROM conversations WHERE id = $1`, id) == 1
	}
	del := func(id uuid.UUID, headers map[string]string) int {
		return send(f.router, http.MethodDelete, rbacOrgPath+"/conversations/"+id.String(), "", headers).Code
	}

	target := deletable(a)
	require.Equal(t, http.StatusNotFound, del(target, f.asMember(b, permission.ChatUse, permission.ConversationsRead)), "reading is not deleting")
	require.True(t, exists(target))

	require.Equal(t, http.StatusNoContent, del(target, f.asMember(b, permission.ChatUse, permission.ConversationsDelete)))
	require.False(t, exists(target), "conversations.delete removes another user's conversation")

	own := deletable(a)
	require.Equal(t, http.StatusNoContent, del(own, f.asMember(a, permission.ChatUse)), "a creator may always delete their own")
	require.False(t, exists(own))

	adminConv := deletable(f.admin)
	require.Equal(t, http.StatusNotFound, del(adminConv, f.asMember(b, permission.ChatUse, permission.ConversationsDelete)),
		"nobody but the admin deletes the admin's conversation")
	require.True(t, exists(adminConv))

	memberConv := deletable(a)
	require.Equal(t, http.StatusNoContent, del(memberConv, f.asAdmin()), "the admin holds conversations.delete")
	require.False(t, exists(memberConv))
}

// TestConversations_MemberCannotReadAdminConversationByID is Review Focus 2: the platform admin's existing conversations
// stay hidden from a member who holds conversations.read, on every direct-id read, and answer as an unknown id does.
func TestConversations_MemberCannotReadAdminConversationByID(t *testing.T) {
	f := newRBACFixture(t)
	a, b := f.member(t, "a"), f.member(t, "b")
	adminConv, adminRun := f.conversationOf(t, f.admin, "bí mật của admin")
	adminImage := f.imageOf(t, f.admin, adminConv, f.asAdmin())
	memberConv, memberRun := f.conversationOf(t, a, "câu hỏi của A")
	memberImage := f.imageOf(t, a, memberConv, f.asMember(a, permission.ChatUse))
	reader := f.asMember(b, permission.ChatUse, permission.ConversationsRead)
	unknownConv, unknownImage, unknownRun := uuid.New(), uuid.New(), uuid.New()

	// Each read names the admin's path and an unknown id's twin of it. The unknown id must answer with the same status; where
	// the code is identical too, sameCode says so. An unknown conversation has no files, so on the file routes the unknown
	// id is ATTACHMENT_NOT_FOUND where the admin's conversation is CONVERSATION_NOT_FOUND: both are 404.
	type read struct {
		name, code    string
		sameCode      bool
		hidden, other string
	}
	adm, unk := "/conversations/"+adminConv.String(), "/conversations/"+unknownConv.String()
	file, unkFile := "/attachments/"+adminImage, "/attachments/"+unknownImage.String()
	const convMissing, notFound = "CONVERSATION_NOT_FOUND", "NOT_FOUND"
	reads := []read{
		{"conversation", convMissing, true, adm, unk},
		{"messages", convMissing, true, adm + "/messages", unk + "/messages"},
		{"attachment list", convMissing, false, adm + "/attachments", ""},
		{"attachment", convMissing, false, adm + file, unk + unkFile},
		{"attachment image", convMissing, false, adm + file + "/image", unk + unkFile + "/image"},
		{"attachment content", convMissing, false, adm + file + "/content", unk + unkFile + "/content"},
		{"inspector run", notFound, true, "/runs/" + adminRun.String() + "/inspector", "/runs/" + unknownRun.String() + "/inspector"},
	}
	callsBefore := f.attachmentCallCount()
	for _, r := range reads {
		hiddenStatus, hiddenBody := f.get(r.hidden, reader)
		require.Equal(t, http.StatusNotFound, hiddenStatus, r.name+": "+hiddenBody)
		require.Equal(t, r.code, rbacErrorCode(t, hiddenBody), r.name)
		require.NotContains(t, hiddenBody, "bí mật")
		if r.other == "" {
			continue
		}
		unknownStatus, unknownBody := f.get(r.other, reader)
		require.Equal(t, unknownStatus, hiddenStatus, r.name+" answers as an unknown id does")
		if r.sameCode {
			require.Equal(t, rbacErrorCode(t, unknownBody), rbacErrorCode(t, hiddenBody), r.name)
		}
	}
	require.Equal(t, callsBefore, f.attachmentCallCount(), "ragx was never asked for the admin's attachment")

	// The same member reads a colleague's conversation, attachment image and run: only the admin's is hidden.
	for _, path := range []string{
		"/conversations/" + memberConv.String(),
		"/conversations/" + memberConv.String() + "/messages",
		"/conversations/" + memberConv.String() + "/attachments",
		"/conversations/" + memberConv.String() + "/attachments/" + memberImage,
		"/conversations/" + memberConv.String() + "/attachments/" + memberImage + "/image",
		"/runs/" + memberRun.String() + "/inspector",
	} {
		status, body := f.get(path, reader)
		require.Equal(t, http.StatusOK, status, path+": "+body)
	}

	// Without conversations.read the colleague's data is hidden too, and the admin still reads everything.
	noRead := f.asMember(b, permission.ChatUse)
	status, _ := f.get("/runs/"+memberRun.String()+"/inspector", noRead)
	require.Equal(t, http.StatusNotFound, status)
	for _, path := range []string{"/conversations/" + adminConv.String(), "/runs/" + adminRun.String() + "/inspector", "/conversations/" + memberConv.String() + "/attachments/" + memberImage + "/image"} {
		status, body := f.get(path, f.asAdmin())
		require.Equal(t, http.StatusOK, status, path+": "+body)
	}

	// A reader cannot save a colleague's file into a KB, and cannot do it for the admin's either.
	for _, conv := range []struct {
		id    uuid.UUID
		image string
	}{{memberConv, memberImage}, {adminConv, adminImage}} {
		res := send(f.router, http.MethodPost, rbacOrgPath+"/conversations/"+conv.id.String()+"/attachments/"+conv.image+"/save-to-kb", "",
			f.asMember(b, permission.ChatUse, permission.ConversationsRead, permission.KnowledgeBasesUpdate))
		require.Equal(t, http.StatusNotFound, res.Code, "saving is writing")
	}
}

// D12 end to end: the stored data-usage part, the run summary of the detail and the inspector all carry an amount for
// the admin and a holder of usage.read, and none for a member without it (the key is absent, not null).
func TestConversations_MemberReadsNoCostWithoutUsageRead(t *testing.T) {
	f := newRBACFixture(t)
	a := f.member(t, "a")
	conv, run := f.conversationOf(t, a, "câu hỏi của A")
	ctx := context.Background()
	_, err := f.pool.Exec(ctx, `UPDATE runs SET cost_usd = 0.5, input_tokens = 30, output_tokens = 7 WHERE id = $1`, run)
	require.NoError(t, err)
	_, err = f.pool.Exec(ctx, `UPDATE messages SET parts = $2::jsonb WHERE conversation_id = $1`, conv,
		`[{"type":"text","text":"trả lời"},{"type":"data-usage","id":"u","data":{"inputTokens":30,"outputTokens":7,"costUsd":0.5,"ttftMs":1}}]`)
	require.NoError(t, err)

	inspector := func(headers map[string]string) string {
		res := send(f.router, http.MethodGet, rbacOrgPath+"/runs/"+run.String()+"/inspector", "", headers)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		return res.Body.String()
	}
	reads := func(headers map[string]string) (detail, messages, inspected string) {
		status, detail := f.get("/conversations/"+conv.String(), headers)
		require.Equal(t, http.StatusOK, status, detail)
		status, messages = f.get("/conversations/"+conv.String()+"/messages", headers)
		require.Equal(t, http.StatusOK, status, messages)
		return detail, messages, inspector(headers)
	}

	owner := f.asMember(a, permission.ChatUse)
	detail, messages, inspected := reads(owner)
	for name, body := range map[string]string{"detail": detail, "messages": messages, "inspector": inspected} {
		require.NotContains(t, body, "costUsd", "%s must carry no amount for a member without usage.read", name)
	}
	require.Contains(t, detail, `"lastRun"`, "the run summary stays, only the amount goes")
	require.Contains(t, messages, `"inputTokens":30`, "tokens in the usage part stay")
	require.Contains(t, inspected, `"inputTokens":30`)

	for name, headers := range map[string]map[string]string{
		"member with usage.read": f.asMember(a, permission.ChatUse, permission.UsageRead),
		"platform admin":         f.asAdmin(),
	} {
		detail, messages, inspected = reads(headers)
		for part, body := range map[string]string{"detail": detail, "messages": messages, "inspector": inspected} {
			require.Contains(t, body, `"costUsd":0.5`, "%s keeps the amount for the %s", part, name)
		}
	}
}
