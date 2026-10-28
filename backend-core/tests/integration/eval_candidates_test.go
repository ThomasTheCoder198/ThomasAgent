package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	evalcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/controller"
	evalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/repository"
	evalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/service"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const (
	candidateMaxRunes       = 8000
	runStepsDetailMigration = "20261021000002_run_steps_detail.sql"
	candidateFirstQuestion  = "Nghỉ phép mấy ngày?"
)

type candidateFixture struct {
	*chatAPIFixture
	other uuid.UUID // a second user of org-a
	orgB  uuid.UUID // a user acting in org-b
}

func newCandidateFixture(t *testing.T) *candidateFixture {
	t.Helper()
	f := &candidateFixture{chatAPIFixture: newChatAPIFixture(t)}
	pool := f.llm.pool
	f.other = seedUser(t, pool, "u2@test.local")
	f.orgB = seedUser(t, pool, "b@test.local")
	svc := evalservice.NewCandidateService(pool, convrepository.NewRunRepo(), convrepository.NewConversationRepo(), convrepository.NewMessageRepo(),
		evalrepository.NewCandidateRepo(), candidateMaxRunes, time.Now)
	c := evalcontroller.NewCandidateController(svc, config.ConversationConfig{PageDefaultLimit: 2, PageMaxLimit: 5}, testMaxBodyBytes)
	f.router.POST(evalcontroller.AddPath, c.HandleAddCandidate)
	f.router.GET(evalcontroller.ListPath, c.HandleListCandidates)
	f.router.DELETE(evalcontroller.DeletePath, c.HandleDeleteCandidate)
	return f
}

// seedTurn stores a conversation of user in org with two earlier messages, a question and an answered run whose
// answer carries one source-document part. It returns the run and the conversation.
func (f *candidateFixture) seedTurn(t *testing.T, org string, user uuid.UUID, question string) (run convmodel.Run, conversation uuid.UUID) {
	t.Helper()
	pool := f.llm.pool
	ctx := conversationContext(org, user)
	agent, conversation := seedAgent(t, pool, org, "cand-"+uuid.NewString()), uuid.New()
	_, _, err := f.store.EnsureConversation(ctx, conversation, agent, user)
	require.NoError(t, err)
	messages := convrepository.NewMessageRepo()
	require.NoError(t, messages.InsertMessage(ctx, pool, conversation, userText("u-"+uuid.NewString(), candidateFirstQuestion)))
	require.NoError(t, messages.InsertMessage(ctx, pool, conversation, convmodel.Message{ID: "a-" + uuid.NewString(), Role: convmodel.RoleAssistant,
		Parts: json.RawMessage(`[{"type":"text","text":"12 ngày [1]"}]`)}))
	assistantID := "a-" + uuid.NewString()
	run, _, err = f.store.BeginRun(ctx, submitInput(conversation, agent, "u-"+uuid.NewString(), question, assistantID))
	require.NoError(t, err)
	require.NoError(t, messages.InsertMessage(ctx, pool, conversation, convmodel.Message{ID: assistantID, Role: convmodel.RoleAssistant,
		Parts: json.RawMessage(`[{"type":"text","text":"6 ngày [1]"},{"type":"source-document","sourceId":"s1","title":"Quy chế","filename":"quy-che.pdf",` +
			`"providerMetadata":{"thomas":{"pageStart":3}}}]`)}))
	return run, conversation
}

type candidateReply struct {
	Status int
	ID     string
	Body   string
}

func (f *candidateFixture) post(org string, user uuid.UUID, run uuid.UUID, body string) candidateReply {
	res := send(f.router, http.MethodPost, "/api/v1/orgs/"+org+"/runs/"+run.String()+"/eval-candidate", body, map[string]string{headerTestUserID: user.String()})
	return replyOf(res)
}

func replyOf(res *httptest.ResponseRecorder) candidateReply {
	var body struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(res.Body.Bytes(), &body)
	return candidateReply{Status: res.Code, ID: body.Data.ID, Body: res.Body.String()}
}

type candidatePage struct {
	Items      []map[string]any
	NextCursor string
}

func (p candidatePage) IDs() []string {
	ids := make([]string, 0, len(p.Items))
	for _, item := range p.Items {
		ids = append(ids, item["id"].(string))
	}
	return ids
}

func (f *candidateFixture) list(t *testing.T, org string, user uuid.UUID, query string) candidatePage {
	t.Helper()
	path := "/api/v1/orgs/" + org + "/eval-candidates"
	if query != "" {
		path += "?" + query
	}
	res := send(f.router, http.MethodGet, path, "", map[string]string{headerTestUserID: user.String()})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var body struct {
		Data []map[string]any `json:"data"`
		Meta struct {
			Page struct {
				Cursor *string `json:"cursor"`
			} `json:"page"`
		} `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
	page := candidatePage{Items: body.Data}
	if body.Meta.Page.Cursor != nil {
		page.NextCursor = *body.Meta.Page.Cursor
	}
	return page
}

func (f *candidateFixture) del(org string, user uuid.UUID, id string) int {
	return send(f.router, http.MethodDelete, "/api/v1/orgs/"+org+"/eval-candidates/"+id, "", map[string]string{headerTestUserID: user.String()}).Code
}

func (f *candidateFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	return countRows(t, f.llm.pool, query, args...)
}

func TestCandidates_AddCopiesTheStoredConversationNotTheRequest(t *testing.T) {
	f := newCandidateFixture(t)
	run, conversation := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")

	first := f.post("org-a", f.user, run.ID, `{"label":"good","note":"x"}`)
	require.Equal(t, http.StatusCreated, first.Status, first.Body)

	var question, answer, history, sources, label, note, tenantID string
	var userID, conv uuid.UUID
	require.NoError(t, f.llm.pool.QueryRow(context.Background(), `SELECT question, answer, history::text, sources::text, label, note, tenant_id, user_id, conversation_id
		FROM eval_candidates WHERE id = $1`, first.ID).Scan(&question, &answer, &history, &sources, &label, &note, &tenantID, &userID, &conv))
	require.Equal(t, "Con trong thử việc thì sao?", question)
	require.Equal(t, "6 ngày [1]", answer)
	require.JSONEq(t, `[{"role":"user","text":"`+candidateFirstQuestion+`"},{"role":"assistant","text":"12 ngày [1]"}]`, history)
	require.JSONEq(t, `[{"title":"Quy chế","filename":"quy-che.pdf","providerMetadata":{"thomas":{"pageStart":3}}}]`, sources)
	require.Equal(t, []string{"good", "x", "org-a"}, []string{label, note, tenantID})
	require.Equal(t, f.user, userID)
	require.Equal(t, conversation, conv)

	forged := f.post("org-a", f.user, run.ID, `{"label":"good","question":"x","answer":"forged"}`)
	require.Equal(t, http.StatusBadRequest, forged.Status, "content is never accepted from the client")
	require.Equal(t, http.StatusBadRequest, f.post("org-a", f.user, run.ID, `{"label":"great"}`).Status)
}

func TestCandidates_DuplicateAddIsIdempotent(t *testing.T) {
	f := newCandidateFixture(t)
	run, _ := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
	first := f.post("org-a", f.user, run.ID, `{"label":"good"}`)
	second := f.post("org-a", f.user, run.ID, `{"label":"bad"}`)
	require.Equal(t, http.StatusCreated, first.Status)
	require.Equal(t, http.StatusOK, second.Status)
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM eval_candidates WHERE run_id = $1`, run.ID))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM eval_candidates WHERE run_id = $1 AND label = 'good'`, run.ID), "label unchanged")
}

func TestCandidates_OrgBCannotAddListOrDeleteOrgAs(t *testing.T) {
	f := newCandidateFixture(t)
	run, _ := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
	c := f.post("org-a", f.user, run.ID, `{"label":"good"}`)
	require.Equal(t, http.StatusNotFound, f.post("org-b", f.orgB, run.ID, `{"label":"good"}`).Status, "org A's run id on org B's path")
	require.Empty(t, f.list(t, "org-b", f.orgB, "").Items)
	require.Empty(t, f.list(t, "org-b", f.user, "").Items, "even the owner of org A's row sees nothing through org B")
	require.Equal(t, http.StatusNotFound, f.del("org-b", f.orgB, c.ID))
	require.Equal(t, http.StatusNotFound, f.del("org-b", f.user, c.ID))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM eval_candidates WHERE id = $1`, c.ID))
}

func TestCandidates_OrgBSessionOnOrgAPathCannotAddThroughRequireOrg(t *testing.T) {
	f := newCandidateFixture(t)
	orgA := seedOrgWithStatus(t, f.llm.pool, "ready")
	run, _ := f.seedTurn(t, orgA, f.user, "Con trong thử việc thì sao?")
	svc := evalservice.NewCandidateService(f.llm.pool, convrepository.NewRunRepo(), convrepository.NewConversationRepo(), convrepository.NewMessageRepo(),
		evalrepository.NewCandidateRepo(), candidateMaxRunes, time.Now)
	controller := evalcontroller.NewCandidateController(svc, config.ConversationConfig{PageDefaultLimit: 2, PageMaxLimit: 5}, testMaxBodyBytes)
	policy := retry.NewPolicy(config.RetryConfig{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
	orgs := orgservice.NewOrganizationService(f.llm.pool, orgrepository.NewOrganizationRepo(), f.ragx.caller(t, f.logs), policy, uuid.NewString)
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(logger(t, f.logs)))
	session := router.Group("", func(ctx *gin.Context) {
		user := f.orgB
		if header := ctx.GetHeader(headerTestUserID); header != "" {
			user = uuid.MustParse(header)
		}
		ctx.Request = ctx.Request.WithContext(authmiddleware.WithUser(platformContext(ctx.Request.Context()), authmodel.User{ID: user}))
		ctx.Next()
	})
	session.Group("", orgmiddleware.RequireOrg(orgs)).POST(evalcontroller.AddPath, controller.HandleAddCandidate)
	path := "/api/v1/orgs/" + orgA + "/runs/" + run.ID.String() + "/eval-candidate"
	foreign := send(router, http.MethodPost, path, `{"label":"good"}`, nil)
	require.Equal(t, http.StatusNotFound, foreign.Code, foreign.Body.String())
	require.Zero(t, f.count(t, `SELECT count(*) FROM eval_candidates`))
	unknown := send(router, http.MethodPost, "/api/v1/orgs/"+uuid.NewString()+"/runs/"+run.ID.String()+"/eval-candidate", `{"label":"good"}`, nil)
	require.Equal(t, http.StatusNotFound, unknown.Code, unknown.Body.String())
	owner := send(router, http.MethodPost, path, `{"label":"good"}`, map[string]string{headerTestUserID: f.user.String()})
	require.Equal(t, http.StatusCreated, owner.Code, owner.Body.String())
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM eval_candidates WHERE tenant_id = $1 AND user_id = $2`, orgA, f.user))
}

func TestCandidates_AnotherUserInTheSameOrgCannotReadOrAddFromTheirRunsOrListThem(t *testing.T) {
	f := newCandidateFixture(t)
	run, _ := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
	c := f.post("org-a", f.user, run.ID, `{"label":"good"}`)
	require.Equal(t, http.StatusNotFound, f.post("org-a", f.other, run.ID, `{"label":"good"}`).Status)
	require.Empty(t, f.list(t, "org-a", f.other, "").Items)
	require.Equal(t, http.StatusNotFound, f.del("org-a", f.other, c.ID))
	require.Equal(t, 1, f.count(t, `SELECT count(*) FROM eval_candidates WHERE id = $1`, c.ID))
	require.Equal(t, http.StatusNotFound, f.post("org-a", f.user, uuid.New(), `{"label":"good"}`).Status, "unknown run")
}

func TestCandidates_ARunWithoutAStoredAnswerIsNotFound(t *testing.T) {
	f := newCandidateFixture(t)
	run, _ := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
	_, err := f.llm.pool.Exec(context.Background(), `DELETE FROM messages WHERE id = $1`, run.AssistantMessageID)
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, f.post("org-a", f.user, run.ID, `{"label":"good"}`).Status)
	require.Zero(t, f.count(t, `SELECT count(*) FROM eval_candidates`))
}

func TestCandidates_DeletingTheConversationRemovesItsCandidates(t *testing.T) {
	f := newCandidateFixture(t)
	run, conversation := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
	f.post("org-a", f.user, run.ID, `{"label":"good"}`)
	res := send(f.router, http.MethodDelete, "/api/v1/orgs/org-a/conversations/"+conversation.String(), "", nil)
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	require.Zero(t, f.count(t, `SELECT count(*) FROM eval_candidates WHERE conversation_id = $1`, conversation))
}

func TestCandidates_TheRetentionPurgeRemovesTheCandidatesOfPurgedConversations(t *testing.T) {
	f := newCandidateFixture(t)
	run, conversation := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
	f.post("org-a", f.user, run.ID, `{"label":"good"}`)
	pool := f.llm.pool
	_, err := pool.Exec(context.Background(), `UPDATE runs SET status = 'completed', finished_at = now() WHERE id = $1`, run.ID)
	require.NoError(t, err)
	_, err = pool.Exec(context.Background(), `UPDATE conversations SET updated_at = now() - interval '90 days' WHERE id = $1`, conversation)
	require.NoError(t, err)
	purged, err := convrepository.NewConversationRepo().PurgeInactiveAcrossTenants(context.Background(), pool, time.Now().Add(-30*24*time.Hour), 100)
	require.NoError(t, err)
	require.Equal(t, int64(1), purged)
	require.Zero(t, f.count(t, `SELECT count(*) FROM eval_candidates`))
}

func TestCandidates_ListPagesNewestFirstWithACursor(t *testing.T) {
	f := newCandidateFixture(t)
	var ids []string
	for range 3 {
		run, _ := f.seedTurn(t, "org-a", f.user, "Con trong thử việc thì sao?")
		ids = append(ids, f.post("org-a", f.user, run.ID, `{"label":"good"}`).ID)
	}
	first := f.list(t, "org-a", f.user, "limit=2")
	require.Equal(t, []string{ids[2], ids[1]}, first.IDs())
	require.NotEmpty(t, first.NextCursor)
	second := f.list(t, "org-a", f.user, "limit=2&cursor="+url.QueryEscape(first.NextCursor))
	require.Equal(t, []string{ids[0]}, second.IDs())
	require.Empty(t, second.NextCursor)
	res := send(f.router, http.MethodGet, "/api/v1/orgs/org-a/eval-candidates?cursor=%21%21", "", nil)
	require.Equal(t, http.StatusBadRequest, res.Code)
	require.Equal(t, http.StatusNoContent, f.del("org-a", f.user, ids[2]))
	require.Equal(t, http.StatusNotFound, f.del("org-a", f.user, ids[2]), "already deleted")
	require.Equal(t, http.StatusNotFound, f.del("org-a", f.user, "not-a-uuid"))
}

// Both directions run on the throwaway container of pgtest, never on a dev database.
func TestCandidates_TheMigrationDownDropsTheTable(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	exists := func(table string) bool {
		var found bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&found))
		return found
	}
	require.True(t, exists("eval_candidates"))
	require.NoError(t, postgres.MigrateDownTo(ctx, pool.Config().ConnString(), migrations.FS, runStepsDetailMigration))
	require.False(t, exists("eval_candidates"))
	require.True(t, exists("conversations"), "the parent tables are untouched")
	require.True(t, exists("runs"))
	require.NoError(t, postgres.Migrate(ctx, pool.Config().ConnString(), migrations.FS, postgres.Up))
	require.True(t, exists("eval_candidates"), "up again")
}

func TestCandidates_ExportListsEveryUserOfTheOrgAndNothingOfAnotherOrg(t *testing.T) {
	f := newCandidateFixture(t)
	runU1, _ := f.seedTurn(t, "org-a", f.user, "Câu hỏi của U1?")
	runU2, _ := f.seedTurn(t, "org-a", f.other, "Câu hỏi của U2?")
	runB, _ := f.seedTurn(t, "org-b", f.orgB, "Câu hỏi của org B?")
	f.post("org-a", f.user, runU1.ID, `{"label":"good"}`)
	f.post("org-a", f.other, runU2.ID, `{"label":"bad","note":"sai"}`)
	f.post("org-b", f.orgB, runB.ID, `{"label":"good"}`)

	lines, err := evalservice.NewCandidateExporter(f.llm.pool, evalrepository.NewCandidateRepo()).Export(orgContext("org-a"))

	require.NoError(t, err)
	require.Len(t, lines, 2)
	require.Equal(t, "Câu hỏi của U1?", lines[0].Question)
	require.Equal(t, "label=bad; sai", lines[1].Note)
	for _, line := range lines {
		require.NotEqual(t, "Câu hỏi của org B?", line.Question)
		require.Empty(t, line.ExpectedAnswer)
	}
}
