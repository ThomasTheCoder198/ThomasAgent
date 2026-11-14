package integration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	budgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/repository"
	budgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convrepo "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	llmrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/repository"
	mcpcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/controller"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ratelimit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagerepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/repository"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

const mcpServerLimiterKey = "0123456789abcdef0123456789abcdef"

// mcpServerFixture is the whole MCP path of one process pair: the real listener route, bearer verification, limits,
// AskService and ChatService over the real worker running the real run loop, against Postgres and Redis containers, a
// scripted provider and a fake ragx.
type mcpServerFixture struct {
	*chatHTTPFixture
	keys   mcpservice.MCPKeyService
	server *httptest.Server
	cfg    config.MCPServerConfig
}

func newMCPServerFixture(t *testing.T) *mcpServerFixture {
	t.Helper()
	f := newChatHTTPFixture(t, chatHTTPOptions{runDeps: func(w *workerFixture, deps *chatservice.RunDeps) {
		deps.Ledger = usageservice.NewLedgerService(w.pool, usagerepository.NewUsageRepo(),
			usageservice.NewModelPriceLookup(w.pool, llmrepository.NewLLMModelRepo(llmrepository.NewProviderRepo())), time.Now)
	}})
	f.models.noFast = true                             // no title call, so every scripted provider turn belongs to the run
	f.models.chat.ProviderTenantID = tenant.PlatformID // only platform-key calls reach the ledger (D6)
	m := &mcpServerFixture{chatHTTPFixture: f, cfg: config.MCPServerConfig{
		Enabled: true, KeyNameMaxRunes: 80, MaxKeysPerAgent: 50, CallsPerKeyPerMinute: 100, MaxConcurrentPerKey: 4,
		AuthFailuresPerIPPerMinute: 20, ProgressInterval: time.Hour, LastUsedResolution: time.Minute, LimiterKey: mcpServerLimiterKey,
	}}
	agents := widgetAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}
	keyRepo := mcprepository.NewKeyRepo()
	m.keys = mcpservice.NewMCPKeyService(mcpservice.MCPKeyServiceParams{
		DB: f.pool, Tx: postgres.NewTransactor(f.pool), Keys: keyRepo, Agents: agents, Audit: audit.NewWriter(),
		Cfg: m.cfg, Random: rand.Reader, Now: time.Now,
	})
	limiter := ratelimit.NewRedisLimiter(f.redis, "test:mcp", []byte(mcpServerLimiterKey))
	verifier := mcpservice.NewMCPAuthService(mcpservice.MCPAuthServiceParams{
		DB: f.pool, Keys: keyRepo, Agents: agents, Failures: limiter, ClientIP: httpx.NewClientIPResolver("", nil).Resolve,
		Cfg: m.cfg, Now: time.Now,
	})
	limits := mcpservice.NewLimits(mcpservice.LimitsParams{
		DB: f.pool, Limiter: limiter, Usage: keyRepo, Cfg: m.cfg, Now: time.Now,
		Budget: budgetservice.NewBudgetService(f.pool, budgetrepository.NewBudgetRepo(), usagerepository.NewUsageRepo(),
			config.BudgetConfig{DailyUSD: budgetMaxUSD, RunUSD: budgetMaxUSD, MaxUSD: budgetMaxUSD}, time.Now),
	})
	ask := mcpservice.NewAskService(mcpservice.AskServiceParams{Runner: f.chatSvc, Limits: limits, MessageMaxRunes: 8000, Cfg: m.cfg})
	handler := mcpcontroller.NewMCPToolHandler(mcpcontroller.MCPToolHandlerParams{
		Ask: ask, Agents: agents, Verifier: verifier, Log: logger(t, f.logs), Metrics: noopMCPMetrics{}, Version: "test", QuestionMaxRunes: 8000,
	})
	engine := httpx.NewRouter(httpx.NewSlogErrorLogger(logger(t, f.logs)), httpx.LogAccess(logger(t, f.logs)))
	engine.Any(mcpmodel.EndpointRoute, mcpcontroller.ServeMCP(handler))
	m.server = httptest.NewServer(engine)
	t.Cleanup(m.server.Close)
	return m
}

type noopMCPMetrics struct{}

func (noopMCPMetrics) ObserveMCPRequest(string, time.Duration) {}

func (m *mcpServerFixture) createKey(t *testing.T, name string) (id uuid.UUID, secret string) {
	t.Helper()
	view, secret, err := m.keys.Create(tenant.WithID(t.Context(), testOrgID), m.agent, mcpmodel.KeyInput{Name: name})
	require.NoError(t, err)
	return view.Key.ID, secret
}

func (m *mcpServerFixture) endpoint(agent uuid.UUID) string {
	return m.server.URL + "/mcp/v1/agents/" + agent.String()
}

type bearerTransport struct{ secret string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.secret)
	return http.DefaultTransport.RoundTrip(r)
}

func (m *mcpServerFixture) session(t *testing.T, secret string) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e-client", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: m.endpoint(m.agent), HTTPClient: &http.Client{Transport: bearerTransport{secret}}, DisableStandaloneSSE: true,
	}, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func ask(t *testing.T, session *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask_agent", Arguments: args})
	require.NoError(t, err)
	return res
}

func structuredOf(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func textOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	require.NotEmpty(t, res.Content)
	text, ok := res.Content[0].(*mcp.TextContent)
	require.True(t, ok)
	return text.Text
}

func TestMCPServer_EndToEnd(t *testing.T) {
	f := newMCPServerFixture(t)
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	keyID, secret := f.createKey(t, "e2e")
	session := f.session(t, secret)

	listed, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, listed.Tools, 1)
	tool, err := json.MarshalIndent(listed.Tools[0], "", "  ")
	require.NoError(t, err)
	t.Logf("ask_agent tools/list entry:\n%s", tool)

	f.llm.Push(searchTurn(), genkitxtest.Turn{Text: "Hoàn tiền trong 7 ngày [1].", InputTokens: 50, OutputTokens: 9})
	first := ask(t, session, map[string]any{"question": chatQuestion})
	require.False(t, first.IsError, textOf(t, first))
	require.Equal(t, "Hoàn tiền trong 7 ngày [1].\n\n[1] policy.pdf — trang 1", textOf(t, first))
	out := structuredOf(t, first)
	require.Equal(t, "Hoàn tiền trong 7 ngày [1].", out["answer"])
	sources, ok := out["sources"].([]any)
	require.True(t, ok)
	require.Len(t, sources, 1)
	source := sources[0].(map[string]any)
	require.Len(t, source, 3, "a source carries n, title and page, nothing else")
	require.EqualValues(t, 1, source["n"])
	require.Equal(t, "policy.pdf", source["title"])
	require.EqualValues(t, 1, source["page"])
	conversationID, _ := out["conversationId"].(string)
	_, err = uuid.Parse(conversationID)
	require.NoError(t, err)
	require.NotEmpty(t, out["requestId"])
	pretty, err := json.MarshalIndent(first, "", "  ")
	require.NoError(t, err)
	t.Logf("CallToolResult:\n%s", pretty)

	// The conversation belongs to the key, and its run is marked as an MCP run.
	var channel, owner string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT channel, mcp_key_id::text FROM conversations WHERE id = $1`, conversationID).Scan(&channel, &owner))
	require.Equal(t, "mcp", channel)
	require.Equal(t, keyID.String(), owner)
	f.waitForConversationStatuses(t, conversationID, "completed")

	// A second call with the id sees the first turn: the provider's request carries it.
	f.llm.Push(genkitxtest.Turn{Text: "Vâng, 7 ngày."})
	second := ask(t, session, map[string]any{"question": "Còn bao lâu nữa?", "conversationId": conversationID})
	require.False(t, second.IsError, textOf(t, second))
	require.Equal(t, conversationID, structuredOf(t, second)["conversationId"])
	requests := f.llm.Requests()
	last, err := json.Marshal(requests[len(requests)-1].Body)
	require.NoError(t, err)
	require.Contains(t, string(last), chatQuestion, "the history reaches the model")
	require.Contains(t, string(last), "Hoàn tiền trong 7 ngày [1].")
	require.Equal(t, 4, countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, conversationID))

	// Another key of the same Agent cannot read or continue it.
	_, otherSecret := f.createKey(t, "other")
	stranger := ask(t, f.session(t, otherSecret), map[string]any{"question": "Tôi đọc được không?", "conversationId": conversationID})
	require.True(t, stranger.IsError)
	require.True(t, strings.HasPrefix(textOf(t, stranger), "CONVERSATION_NOT_FOUND: "), textOf(t, stranger))
	require.Nil(t, stranger.StructuredContent)

	// A run's spend is attributed to the key (the ledger row carries it).
	require.Eventually(t, func() bool {
		return countRows(t, f.pool, `SELECT count(*) FROM llm_usage WHERE conversation_id = $1 AND mcp_key_id = $2`, conversationID, keyID) > 0
	}, chatEventuallyFor, chatEventuallyGap)
}

func (m *mcpServerFixture) waitForConversationStatuses(t *testing.T, conversation string, want ...string) {
	t.Helper()
	require.Eventually(t, func() bool {
		rows, err := m.pool.Query(t.Context(), `SELECT status FROM runs WHERE conversation_id = $1 ORDER BY started_at, id`, conversation)
		require.NoError(t, err)
		defer rows.Close()
		var got []string
		for rows.Next() {
			var status string
			require.NoError(t, rows.Scan(&status))
			got = append(got, status)
		}
		return strings.Join(got, ",") == strings.Join(want, ",")
	}, chatEventuallyFor, chatEventuallyGap, "run statuses of the conversation")
}

func TestMCPServer_InvalidKeysAreOneIdentical401(t *testing.T) {
	f := newMCPServerFixture(t)
	revokedID, revoked := f.createKey(t, "revoked")
	_, err := f.keys.Revoke(tenant.WithID(t.Context(), testOrgID), f.agent, revokedID)
	require.NoError(t, err)
	post := func(url, authorization string) (int, string, string) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		return res.StatusCode, res.Header.Get("WWW-Authenticate"), readBody(t, res)
	}
	_, live := f.createKey(t, "live")
	wrongAgent := f.endpoint(uuid.New())
	bodies := map[string]bool{}
	for name, attempt := range map[string]func() (int, string, string){
		"missing":       func() (int, string, string) { return post(f.endpoint(f.agent), "") },
		"unknown":       func() (int, string, string) { return post(f.endpoint(f.agent), "Bearer mcp_"+strings.Repeat("A", 32)) },
		"revoked":       func() (int, string, string) { return post(f.endpoint(f.agent), "Bearer "+revoked) },
		"malformed":     func() (int, string, string) { return post(f.endpoint(f.agent), "Bearer short") },
		"other agent's": func() (int, string, string) { return post(wrongAgent, "Bearer "+live) },
	} {
		status, challenge, body := attempt()
		require.Equal(t, http.StatusUnauthorized, status, name)
		require.Equal(t, "Bearer", challenge, name)
		var parsed struct {
			Error struct{ Code string } `json:"error"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &parsed), name)
		require.Equal(t, "MCP_KEY_INVALID", parsed.Error.Code, name)
		bodies[parsed.Error.Code] = true
	}
	require.Len(t, bodies, 1)
}

func TestMCPServer_RevokeMidRun(t *testing.T) {
	f := newMCPServerFixture(t)
	f.ragx.setResponder(ragxJSON(http.StatusOK, ragxSearchBody))
	keyID, secret := f.createKey(t, "revoked-mid-run")
	session := f.session(t, secret)
	f.llm.Push(searchTurn(), genkitxtest.Turn{Text: "Hoàn tiền trong 7 ngày [1]."})
	inRun, release := make(chan struct{}), make(chan struct{})
	f.llm.OnRequest(func(ctx context.Context, _ genkitxtest.Request) {
		select {
		case inRun <- struct{}{}:
		default:
			return
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
	})

	type outcome struct {
		res *mcp.CallToolResult
		err error
	}
	finished := make(chan outcome, 1)
	go func() {
		res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": chatQuestion}})
		finished <- outcome{res, err}
	}()
	select {
	case <-inRun:
	case <-time.After(chatEventuallyFor):
		t.Fatal("the run never reached the model")
	}
	_, err := f.keys.Revoke(tenant.WithID(t.Context(), testOrgID), f.agent, keyID)
	require.NoError(t, err)
	close(release)

	got := <-finished
	require.NoError(t, got.err)
	require.False(t, got.res.IsError, "the running call finishes: revocation is checked per request")
	require.Equal(t, "Hoàn tiền trong 7 ngày [1].", structuredOf(t, got.res)["answer"])

	_, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "ask_agent", Arguments: map[string]any{"question": "again"}})
	require.Error(t, err, "the next call is refused")
	req, rerr := http.NewRequestWithContext(t.Context(), http.MethodPost, f.endpoint(f.agent), strings.NewReader(`{}`))
	require.NoError(t, rerr)
	req.Header.Set("Authorization", "Bearer "+secret)
	res, rerr := http.DefaultClient.Do(req)
	require.NoError(t, rerr)
	defer res.Body.Close()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
}

func TestMCPPurge_DeletesOnlyOldMCPConversations(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := t.Context()
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	now := time.Now().UTC()
	insert := func(org string, agent, key uuid.UUID, channel string, age time.Duration) uuid.UUID {
		id := uuid.New()
		var err error
		switch channel {
		case "mcp":
			_, err = pool.Exec(ctx, `INSERT INTO conversations (id,tenant_id,agent_id,channel,mcp_key_id,updated_at) VALUES ($1,$2,$3,'mcp',$4,$5)`, id, org, agent, key, now.Add(-age))
		default:
			user := seedUser(t, pool, uuid.NewString()+"@example.com")
			_, err = pool.Exec(ctx, `INSERT INTO conversations (id,tenant_id,agent_id,user_id,updated_at) VALUES ($1,$2,$3,$4,$5)`, id, org, agent, user, now.Add(-age))
		}
		require.NoError(t, err)
		return id
	}
	agentA, agentB := seedAgent(t, pool, "org-a", "A"), seedAgent(t, pool, "org-b", "B")
	keyA, keyB := uuid.New(), uuid.New()
	require.NoError(t, insertMCPKey(ctx, pool, keyA.String(), "org-a", agentA.String(), "a", `\x01`))
	require.NoError(t, insertMCPKey(ctx, pool, keyB.String(), "org-b", agentB.String(), "b", `\x02`))
	const day = 24 * time.Hour
	oldA := insert("org-a", agentA, keyA, "mcp", 16*day)
	oldB := insert("org-b", agentB, keyB, "mcp", 20*day)
	recent := insert("org-a", agentA, keyA, "mcp", 14*day)
	oldApp := insert("org-a", agentA, uuid.Nil, "app", 20*day)
	running := insert("org-a", agentA, keyA, "mcp", 30*day)
	_, err := pool.Exec(ctx, `INSERT INTO runs (id,tenant_id,conversation_id,assistant_message_id,status,deadline_at) VALUES ($1,'org-a',$2,'a','running',$3)`, uuid.New(), running, now.Add(time.Hour))
	require.NoError(t, err)
	// A ledger row of a purged conversation stays: spend history outlives the transcript.
	_, err = pool.Exec(ctx, `INSERT INTO llm_usage (call_key, tenant_id, conversation_id, mcp_key_id, provider, model_ref, role, cost_source, outcome)
		VALUES ('purge-test','org-a',$1,$2,'p','m','chat.default','unknown','success')`, oldA, keyA)
	require.NoError(t, err)

	service := convservice.NewMCPRetentionService(pool, convrepo.NewConversationRepo(),
		config.MCPServerConfig{Retention: 15 * day, PurgeBatch: 1}, func() time.Time { return now })
	count, err := service.PurgeInactiveMCPConversations(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)

	exists := func(id uuid.UUID) bool {
		return countRows(t, pool, `SELECT count(*) FROM conversations WHERE id = $1`, id) == 1
	}
	require.False(t, exists(oldA))
	require.False(t, exists(oldB))
	require.True(t, exists(recent), "inside the retention")
	require.True(t, exists(oldApp), "an app conversation is not the MCP job's")
	require.True(t, exists(running), "a conversation with a running run is kept")
	require.Equal(t, 1, countRows(t, pool, `SELECT count(*) FROM llm_usage WHERE mcp_key_id = $1`, keyA), "llm_usage rows stay")
}
