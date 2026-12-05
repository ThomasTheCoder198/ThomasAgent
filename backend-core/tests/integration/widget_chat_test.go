package integration

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/oncegate"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
	widgetmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/middleware"
	widgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

const (
	widgetChatPath     = "/public/v1/widgets/test/chat"
	widgetStopFormat   = "/public/v1/widgets/test/runs/%s/stop"
	widgetFirstVisitor = "vis_0123456789abcdefghijkl"
	widgetOtherVisitor = "vis_abcdefghijkl0123456789"
	headerConversation = "X-Conversation-Id"
	// widgetMinuteCap is the per-visitor per-minute budget the fixture sets, so the third message is the first refused.
	widgetMinuteCap = 2
)

type noopWidgetMetrics struct{}

func (noopWidgetMetrics) ObserveWidgetSession(string)     {}
func (noopWidgetMetrics) ObserveWidgetRateLimited(string) {}

// widgetChatFixture is the real public chat route (PublicChatService over the real ChatService, relay and worker) with
// a token stub in place of the signed visitor token, over two visitors of one widget.
type widgetChatFixture struct {
	*chatHTTPFixture
	widgetID uuid.UUID
	blocked  *blockedMetrics
}

// blockedMetrics records core_widget_budget_blocked_total increments by scope.
type blockedMetrics struct {
	mu     sync.Mutex
	scopes []string
}

func (m *blockedMetrics) ObserveWidgetBudgetBlocked(scope string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scopes = append(m.scopes, scope)
}

func (m *blockedMetrics) seen() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.scopes...)
}

func newWidgetChatFixture(t *testing.T) *widgetChatFixture {
	t.Helper()
	return newWidgetChatFixtureWithOptions(t, false)
}

func newWidgetChatFixtureWithOptions(t *testing.T, noWorker bool) *widgetChatFixture {
	t.Helper()
	f := newChatHTTPFixture(t, chatHTTPOptions{noWorker: noWorker, runDeps: func(w *workerFixture, deps *chatservice.RunDeps) {
		deps.Ledger = usageservice.NewLedgerService(w.pool, usagerepository.NewUsageRepo(),
			usageservice.NewModelPriceLookup(w.pool, llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())), time.Now)
	}})
	f.models.noFast = true
	f.models.chat.ProviderTenantID = tenant.PlatformID // only platform-key calls reach the ledger (D6)
	w := &widgetChatFixture{chatHTTPFixture: f, widgetID: uuid.New(), blocked: &blockedMetrics{}}
	_, err := f.pool.Exec(t.Context(), `INSERT INTO widgets(id,tenant_id,agent_id,public_key,enabled,retention_days) VALUES ($1,$2,$3,'wk_AAAAAAAAAAAAAAAAAAAAAAAA',true,90)`,
		w.widgetID, testOrgID, f.agent)
	require.NoError(t, err)
	for _, visitor := range []string{widgetFirstVisitor, widgetOtherVisitor} {
		_, err = f.pool.Exec(t.Context(), `INSERT INTO widget_visitors(id,tenant_id,widget_id,credential_hash) VALUES ($1,$2,$3,'\x00')`, visitor, testOrgID, w.widgetID)
		require.NoError(t, err)
	}
	limiter := ratelimit.NewRedisLimiter(f.redis, "test:widget", []byte("0123456789abcdef0123456789abcdef"))
	svc := widgetservice.NewPublicChatService(widgetservice.PublicChatParams{
		DB: f.pool, Widgets: widgetrepository.NewWidgetRepo(), Visitors: widgetrepository.NewVisitorRepo(), Chat: f.chatSvc,
		Limiter: limiter, Metrics: noopWidgetMetrics{},
		Budget: widgetservice.NewWidgetBudget(widgetservice.WidgetBudgetParams{
			DB: f.pool, Platform: budgetservice.NewBudgetService(f.pool, budgetrepository.NewBudgetRepo(), usagerepository.NewUsageRepo(),
				config.BudgetConfig{DailyUSD: budgetMaxUSD, RunUSD: budgetMaxUSD, MaxUSD: budgetMaxUSD}, time.Now),
			Widgets: widgetrepository.NewWidgetRepo(), Visitors: widgetrepository.NewVisitorRepo(),
			Gate: oncegate.New(f.redis, "test:widget"), Audit: audit.NewWriter(), Metrics: w.blocked, Log: slog.New(slog.DiscardHandler), Now: time.Now,
		}),
		Cfg: config.WidgetConfig{MessagesPerVisitorPerMinute: widgetMinuteCap, MessagesPerVisitorPerDay: 100, MessagesPerIPPerMinute: 100},
	})
	controller := widgetcontroller.NewPublicChatController(svc, httpx.NewClientIPResolver("", nil), config.HTTPConfig{
		MaxBodyBytes: testMaxBodyBytes, RequestTimeout: time.Minute, EventStreamHeartbeat: time.Second, EventStreamWriteTimeout: 2 * time.Second,
	}, testMaxBodyBytes)
	claims := func(visitor string) widgetmodel.VisitorClaims {
		return widgetmodel.VisitorClaims{TenantID: testOrgID, WidgetID: w.widgetID, AgentID: f.agent, VisitorID: visitor}
	}
	inSession := func(visitor string, session uuid.UUID) widgetmodel.VisitorClaims {
		c := claims(visitor)
		c.SessionID = session
		return c
	}
	public := f.router.Group("/public/v1/widgets/:key", widgetmiddleware.VisitorAuth(historyAuthenticator{claims: map[string]widgetmodel.VisitorClaims{
		"first": claims(widgetFirstVisitor), "other": claims(widgetOtherVisitor),
		"page-a": inSession(widgetFirstVisitor, widgetPageA), "page-b": inSession(widgetFirstVisitor, widgetPageB)}}))
	public.POST("/chat", controller.HandleChat)
	public.POST("/runs/:runId/stop", controller.HandleStop)
	return w
}

func (w *widgetChatFixture) body(conversation string, text string) string {
	id := "null"
	if conversation != "" {
		id = fmt.Sprintf("%q", conversation)
	}
	return fmt.Sprintf(`{"conversationId":%s,"message":{"id":%q,"role":"user","parts":[{"type":"text","text":%q}]}}`, id, "m-"+uuid.NewString(), text)
}

func (w *widgetChatFixture) send(t *testing.T, ctx context.Context, token, path, body string) *http.Response {
	t.Helper()
	return w.post(ctx, t, path, body, "Authorization", "Bearer "+token)
}

// finish reads a response to its [DONE] frame and returns every payload.
func (w *widgetChatFixture) finish(t *testing.T, res *http.Response) []string {
	t.Helper()
	done, seen := sseUntil(t, bufio.NewReader(res.Body), doneFrame)
	require.Equal(t, doneFrame, done)
	return seen
}

func TestWidgetChat_StreamsStoresAndMarksTheWidgetRun(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.llm.Push(genkitxtest.Turn{Text: "Mình là trợ lý.", InputTokens: 20, OutputTokens: 5})

	res := w.send(t, context.Background(), "first", widgetChatPath, w.body("", "Xin chào"))
	defer res.Body.Close()

	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "v1", res.Header.Get("x-vercel-ai-ui-message-stream"))
	conversation := res.Header.Get(headerConversation)
	_, err := uuid.Parse(conversation)
	require.NoError(t, err, "the frame learns the new conversation id from the header")
	seen := w.finish(t, res)
	require.Equal(t, "finish", sseType(seen[len(seen)-2]), "%v", seen)

	var channel, visitor string
	var user, widget *string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT channel, user_id::text, widget_id::text, visitor_id FROM conversations WHERE id = $1`, conversation).Scan(&channel, &user, &widget, &visitor))
	require.Equal(t, "widget", channel)
	require.Nil(t, user, "a visitor conversation has no user")
	require.Equal(t, w.widgetID.String(), *widget)
	require.Equal(t, widgetFirstVisitor, visitor)
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conversation), "the question and the answer are stored")
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM runs WHERE conversation_id = $1 AND status = 'completed'`, conversation))
	require.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM llm_usage WHERE conversation_id = $1 AND widget_id = $2 AND visitor_id = $3`, conversation, w.widgetID, widgetFirstVisitor) > 0
	}, chatEventuallyFor, chatEventuallyGap, "the run's ledger rows carry the widget and the visitor")

	// The same visitor continues the same conversation.
	w.llm.Push(genkitxtest.Turn{Text: "Vâng."})
	again := w.send(t, context.Background(), "first", widgetChatPath, w.body(conversation, "Cảm ơn"))
	defer again.Body.Close()
	require.Equal(t, http.StatusOK, again.StatusCode)
	require.Equal(t, conversation, again.Header.Get(headerConversation))
	w.finish(t, again)
	require.Equal(t, 4, countRows(t, w.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conversation))
}

func TestWidgetChat_AnotherVisitorsOrAnUnknownConversationIsNotFoundAndCreatesNothing(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.llm.Push(genkitxtest.Turn{Text: "Xin chào."})
	first := w.send(t, context.Background(), "first", widgetChatPath, w.body("", "Xin chào"))
	defer first.Body.Close()
	owned := first.Header.Get(headerConversation)
	w.finish(t, first)
	w.waitForConversationRuns(t, owned, "completed")

	stranger := w.send(t, context.Background(), "other", widgetChatPath, w.body(owned, "Tôi đọc được không?"))
	defer stranger.Body.Close()
	require.Equal(t, http.StatusNotFound, stranger.StatusCode)
	require.Contains(t, readBody(t, stranger), "CONVERSATION_NOT_FOUND")

	chosen := uuid.NewString()
	made := w.send(t, context.Background(), "other", widgetChatPath, w.body(chosen, "Tôi tự chọn id"))
	defer made.Body.Close()
	require.Equal(t, http.StatusNotFound, made.StatusCode, "a visitor never creates under an id they chose")
	require.Zero(t, countRows(t, w.pool, `SELECT count(*) FROM conversations WHERE id = $1`, chosen))
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, owned), "the owner's conversation is untouched")
}

func (w *widgetChatFixture) waitForConversationRuns(t *testing.T, conversation string, want ...string) {
	t.Helper()
	require.Eventually(t, func() bool {
		rows, err := w.pool.Query(context.Background(), `SELECT status FROM runs WHERE conversation_id = $1 ORDER BY started_at`, conversation)
		require.NoError(t, err)
		defer rows.Close()
		var got []string
		for rows.Next() {
			var status string
			require.NoError(t, rows.Scan(&status))
			got = append(got, status)
		}
		return strings.Join(got, ",") == strings.Join(want, ",")
	}, chatEventuallyFor, chatEventuallyGap)
}

// waitForIdle waits until the visitor has no running run, so the next message is not the one-run-at-a-time refusal.
func (w *widgetChatFixture) waitForIdle(t *testing.T, visitor string) {
	t.Helper()
	require.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM runs r JOIN conversations c ON c.id = r.conversation_id WHERE c.visitor_id = $1 AND r.status = 'running'`, visitor) == 0
	}, chatEventuallyFor, chatEventuallyGap)
}

func TestWidgetChat_OneRunningRunPerVisitorAndStopIsTheirOwn(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.llm.Push(genkitxtest.Turn{Hold: queuedLongEnough, Text: "slow"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := w.send(t, ctx, "first", widgetChatPath, w.body("", "một"))
	defer first.Body.Close()
	reader := bufio.NewReader(first.Body)
	start, _ := sseUntil(t, reader, "start")
	runID := jsonPath(t, start, "messageMetadata", "runId")

	second := w.send(t, context.Background(), "first", widgetChatPath, w.body("", "hai"))
	defer second.Body.Close()
	require.Equal(t, http.StatusConflict, second.StatusCode)
	require.Contains(t, readBody(t, second), "VISITOR_RUN_IN_PROGRESS")

	// Another visitor of the same widget is not blocked by it, and cannot stop it.
	stranger := w.send(t, context.Background(), "other", fmt.Sprintf(widgetStopFormat, runID), "")
	defer stranger.Body.Close()
	require.Equal(t, http.StatusNotFound, stranger.StatusCode)
	exists, err := w.bus.IsStopped(context.Background(), uuid.MustParse(runID))
	require.NoError(t, err)
	require.False(t, exists, "a refused stop never reaches the run")

	own := w.send(t, context.Background(), "first", fmt.Sprintf(widgetStopFormat, runID), "")
	defer own.Body.Close()
	require.Equal(t, http.StatusNoContent, own.StatusCode)
	done, _ := sseUntil(t, reader, doneFrame)
	require.Equal(t, doneFrame, done)
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM runs r JOIN conversations c ON c.id = r.conversation_id WHERE c.visitor_id = $1 AND r.status = 'cancelled'`, widgetFirstVisitor))
}

func TestWidgetChat_ARateLimitIsA429WithRetryAfterAndStartsNoRun(t *testing.T) {
	w := newWidgetChatFixture(t)
	conversation := ""
	for range widgetMinuteCap {
		w.llm.Push(genkitxtest.Turn{Text: "ok"})
		res := w.send(t, context.Background(), "first", widgetChatPath, w.body(conversation, "xin chào"))
		require.Equal(t, http.StatusOK, res.StatusCode)
		conversation = res.Header.Get(headerConversation)
		w.finish(t, res)
		res.Body.Close()
		w.waitForIdle(t, widgetFirstVisitor)
	}

	res := w.send(t, context.Background(), "first", widgetChatPath, w.body(conversation, "quá nhiều"))
	defer res.Body.Close()

	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	require.NotEmpty(t, res.Header.Get("Retry-After"))
	require.Contains(t, readBody(t, res), "RATE_LIMITED")
	require.Equal(t, widgetMinuteCap, countRows(t, w.pool, `SELECT count(*) FROM runs r JOIN conversations c ON c.id = r.conversation_id WHERE c.visitor_id = $1`, widgetFirstVisitor))

	// The other visitor has a budget of their own.
	w.llm.Push(genkitxtest.Turn{Text: "ok"})
	other := w.send(t, context.Background(), "other", widgetChatPath, w.body("", "xin chào"))
	defer other.Body.Close()
	require.Equal(t, http.StatusOK, other.StatusCode)
}

func TestWidgetChat_AnAppRouteCannotReachAVisitorsConversation(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.llm.Push(genkitxtest.Turn{Text: "ok"})
	res := w.send(t, context.Background(), "first", widgetChatPath, w.body("", "xin chào"))
	defer res.Body.Close()
	conversation := res.Header.Get(headerConversation)
	w.finish(t, res)

	app := w.chat(context.Background(), t, w.submitBody(uuid.MustParse(conversation), "tôi là user"))
	defer app.Body.Close()
	require.Equal(t, http.StatusNotFound, app.StatusCode, "a user session never reaches a visitor's conversation")
}

// A run that finishes after its visitor was erased must not write the erased id: the ledger keeps the cost under the
// widget and drops the visitor (R13; the 7.2-2 follow-up).
func TestWidgetUsage_ARunFinishingAfterAnEraseWritesNoVisitor(t *testing.T) {
	w := newWidgetChatFixture(t)
	repo := usagerepository.NewUsageRepo()
	entry := func(key, visitor string) usagemodel.Entry {
		e := ledgerEntry(key, testOrgID, time.Now(), costPtr(0.01))
		e.WidgetID, e.VisitorID = &w.widgetID, visitor
		return e
	}
	_, err := repo.InsertEntry(t.Context(), w.pool, entry("run:a:c1", widgetFirstVisitor))
	require.NoError(t, err)
	var visitor *string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT visitor_id FROM llm_usage WHERE call_key = 'run:a:c1'`).Scan(&visitor))
	require.Equal(t, widgetFirstVisitor, *visitor, "a live visitor is recorded")

	_, err = w.pool.Exec(t.Context(), `DELETE FROM widget_visitors WHERE id = $1`, widgetFirstVisitor)
	require.NoError(t, err)
	_, err = repo.InsertEntry(t.Context(), w.pool, entry("run:a:c2", widgetFirstVisitor))
	require.NoError(t, err)
	var widget *string
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT visitor_id, widget_id::text FROM llm_usage WHERE call_key = 'run:a:c2'`).Scan(&visitor, &widget))
	require.Nil(t, visitor, "an erased visitor is never written back")
	require.Equal(t, w.widgetID.String(), *widget, "the cost still counts for the widget")

	app := ledgerEntry("run:b:c1", testOrgID, time.Now(), costPtr(0.01))
	_, err = repo.InsertEntry(t.Context(), w.pool, app)
	require.NoError(t, err)
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT visitor_id, widget_id::text FROM llm_usage WHERE call_key = 'run:b:c1'`).Scan(&visitor, &widget))
	require.Nil(t, visitor)
	require.Nil(t, widget, "an app call has neither")
}

// Both requests must take their SQL snapshot before either can acquire the visitor lock.
func TestWidgetBegin_ConcurrentMessagesStartOnlyOneRun(t *testing.T) {
	w := newWidgetChatFixtureWithOptions(t, true)
	ctx := visitorctx.With(tenant.WithID(t.Context(), testOrgID), visitorctx.Visitor{ID: widgetFirstVisitor, WidgetID: w.widgetID})
	blocker, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = blocker.Rollback(ctx) }()
	_, err = blocker.Exec(ctx, `SELECT id FROM widget_visitors WHERE id=$1 FOR UPDATE`, widgetFirstVisitor)
	require.NoError(t, err)
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, beginErr := w.chatSvc.Begin(ctx, chatmodel.ChatRequest{
				Channel: chatmodel.ChannelWidget, WidgetID: &w.widgetID, VisitorID: widgetFirstVisitor, AgentID: &w.agent,
				Trigger: chatmodel.TriggerSubmit, Message: chatmodel.UserMessage{ID: uuid.NewString(), Text: "hello", Parts: []byte(`[{"type":"text","text":"hello"}]`)},
			})
			results <- beginErr
		}()
	}
	require.Eventually(t, func() bool {
		return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%widget_visitors%'`) == 2
	}, chatEventuallyFor, chatEventuallyGap)
	require.NoError(t, blocker.Commit(ctx))
	var succeeded, refused int
	for range 2 {
		select {
		case err := <-results:
			if err == nil {
				succeeded++
			} else {
				require.ErrorIs(t, err, errors.ErrVisitorRunInProgress)
				refused++
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	require.Equal(t, 1, succeeded)
	require.Equal(t, 1, refused)
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM runs r JOIN conversations c ON c.id=r.conversation_id WHERE c.visitor_id=$1`, widgetFirstVisitor))
}

func TestWidgetUsage_ConcurrentEraseDoesNotRestoreVisitorID(t *testing.T) {
	w := newWidgetChatFixtureWithOptions(t, true)
	ctx := tenant.WithID(t.Context(), testOrgID)
	erase, err := w.pool.Begin(ctx)
	require.NoError(t, err)
	defer func() { _ = erase.Rollback(ctx) }()
	visitors := widgetrepository.NewVisitorRepo()
	_, err = visitors.Get(ctx, erase, w.widgetID, widgetFirstVisitor, true)
	require.NoError(t, err)
	require.NoError(t, visitors.Erase(ctx, erase, w.widgetID, widgetFirstVisitor))
	entry := ledgerEntry("concurrent-erase", testOrgID, time.Now(), costPtr(0.01))
	entry.WidgetID, entry.VisitorID = &w.widgetID, widgetFirstVisitor
	finished := make(chan error, 1)
	go func() {
		_, insertErr := usagerepository.NewUsageRepo().InsertEntry(ctx, w.pool, entry)
		finished <- insertErr
	}()
	var completed bool
	require.Eventually(t, func() bool {
		select {
		case err := <-finished:
			require.NoError(t, err)
			completed = true
			return true
		default:
			return countRows(t, w.pool, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%INSERT INTO llm_usage%'`) > 0
		}
	}, chatEventuallyFor, chatEventuallyGap)
	require.NoError(t, erase.Commit(ctx))
	if !completed {
		require.NoError(t, <-finished)
	}
	var visitor *string
	require.NoError(t, w.pool.QueryRow(ctx, `SELECT visitor_id FROM llm_usage WHERE call_key=$1`, entry.CallKey).Scan(&visitor))
	require.Nil(t, visitor, "an insert racing an erase must retain cost without restoring the erased visitor")
	require.Equal(t, 1, countRows(t, w.pool, `SELECT count(*) FROM llm_usage WHERE widget_id=$1`, w.widgetID))
}

var (
	widgetPageA = uuid.MustParse("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	widgetPageB = uuid.MustParse("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
)

func TestWidgetChat_ConversationBelongsToThePageSessionThatOpenedIt(t *testing.T) {
	w := newWidgetChatFixture(t)
	w.llm.Push(genkitxtest.Turn{Text: "Xin chào."})
	first := w.send(t, context.Background(), "page-a", widgetChatPath, w.body("", "Xin chào"))
	defer first.Body.Close()
	conversation := first.Header.Get(headerConversation)
	w.finish(t, first)
	w.waitForConversationRuns(t, conversation, "completed")

	var stored uuid.UUID
	require.NoError(t, w.pool.QueryRow(t.Context(), `SELECT widget_session_id FROM conversations WHERE id = $1`, conversation).Scan(&stored))
	require.Equal(t, widgetPageA, stored, "the conversation stores the page session it was opened in")

	// Same visitor, another page load: the conversation is not theirs to continue, and nothing is written.
	again := w.send(t, context.Background(), "page-b", widgetChatPath, w.body(conversation, "Tôi đọc lại được không?"))
	defer again.Body.Close()
	require.Equal(t, http.StatusNotFound, again.StatusCode)
	require.Contains(t, readBody(t, again), "CONVERSATION_NOT_FOUND")
	require.Equal(t, 2, countRows(t, w.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conversation))
	// The run above completed although the worker has no session in its context: a worker never widens or narrows access.
}

func TestWidgetChat_RowsFromBeforePageSessionsAreNeverPubliclyReadable(t *testing.T) {
	w := newWidgetChatFixture(t)
	legacy := uuid.New()
	_, err := w.pool.Exec(t.Context(), `INSERT INTO conversations(id,tenant_id,agent_id,channel,widget_id,visitor_id) VALUES ($1,$2,$3,'widget',$4,$5)`,
		legacy, testOrgID, w.agent, w.widgetID, widgetFirstVisitor)
	require.NoError(t, err)
	res := w.send(t, context.Background(), "page-a", widgetChatPath, w.body(legacy.String(), "Còn đó không?"))
	defer res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, "NULL widget_session_id matches no session")
}
