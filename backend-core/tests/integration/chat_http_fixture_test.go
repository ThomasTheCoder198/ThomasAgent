package integration

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	chatcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	chatPathFormat    = "/api/v1/orgs/%s/chat"
	stopPathFormat    = "/api/v1/orgs/%s/runs/%s/stop"
	steerPathFormat   = "/api/v1/orgs/%s/runs/%s/steer"
	chatTestKey       = "sk-chat-http-key"
	chatQuestion      = "Chính sách hoàn tiền bí mật là gì?"
	chatEvidenceText  = "Hoàn tiền trong 7 ngày."
	headerTestUser    = "X-Test-User"
	headerTestOrg     = "X-Test-Org"
	chatBlockTimeout  = 200 * time.Millisecond
	chatStatusCheck   = 200 * time.Millisecond
	chatEventuallyFor = 15 * time.Second
	chatEventuallyGap = 50 * time.Millisecond
	// The steer queue cap and text limit the fixture's config carries (the production defaults).
	chatSteerMaxPending = 5
	chatSteerMaxRunes   = 2000
)

// chatHTTPFixture is the whole chat path of one process pair: the real chat route (ChatService, relay, stop bus) over
// the real worker handler running the real run loop, against Postgres and Redis testcontainers, a scripted provider
// and a fake ragx that verifies the App token. Only the session and org middleware are replaced by a header-driven stub.
type chatHTTPFixture struct {
	*workerFixture
	server *httptest.Server
	router *gin.Engine
	llm    *genkitxtest.OpenAIServer
	ragx   *fakeRagx
	models *chatModels
	// chat is the API side of the run, so a test can put another route (the widget's) in front of it.
	chatSvc chatservice.ChatService
}

type chatHTTPOptions struct {
	// noWorker leaves chat.runs unconsumed, like a worker that is down.
	noWorker bool
	mutate   func(*config.ChatConfig)
	// runDeps changes what the run loop is built from (a ledger, a budget guard); it sees the fixture's pool.
	runDeps func(f *workerFixture, deps *chatservice.RunDeps)
}

// chatModels resolves the one chat model, and by id the others a test registers; an unregistered id is LLM_MODEL_NOT_FOUND.
type chatModels struct {
	chat llmmodel.ResolvedModel
	byID map[uuid.UUID]llmmodel.ResolvedModel
	// noFast leaves chat.fast unassigned, so a run makes no title call that would consume a scripted provider turn.
	noFast bool
}

func (m *chatModels) Resolve(_ context.Context, role llmmodel.Role) (llmmodel.ResolvedModel, error) {
	if m.noFast && role == llmmodel.RoleChatFast {
		return llmmodel.ResolvedModel{}, errors.ErrLLMRoleNotAssigned
	}
	return m.chat, nil
}

func (m *chatModels) ResolveModel(_ context.Context, id uuid.UUID) (llmmodel.ResolvedModel, error) {
	if resolved, ok := m.byID[id]; ok {
		return resolved, nil
	}
	return llmmodel.ResolvedModel{}, errors.ErrLLMModelNotFound
}

func newChatHTTPFixture(t *testing.T, options chatHTTPOptions) *chatHTTPFixture {
	t.Helper()
	f := &chatHTTPFixture{llm: genkitxtest.NewOpenAIServer(t), ragx: newFakeRagx(t)}
	f.workerFixture = newWorkerFixture(t, func(cfg *config.ChatConfig) {
		cfg.MessageMaxRunes, cfg.RelayStatusCheck = 8000, chatStatusCheck
		cfg.SteerMaxPending, cfg.SteerMaxRunes = chatSteerMaxPending, chatSteerMaxRunes
		if options.mutate != nil {
			options.mutate(cfg)
		}
	})
	f.models = &chatModels{
		chat: llmmodel.ResolvedModel{ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: f.llm.URL + "/api/v1",
			APIKey: chatTestKey, KeyVersion: "v1", ModelRef: "test/chat",
			Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools}},
		byID: map[uuid.UUID]llmmodel.ResolvedModel{},
	}
	calls := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	var adjust []func(*chatservice.RunDeps)
	if options.runDeps != nil {
		adjust = append(adjust, func(deps *chatservice.RunDeps) { options.runDeps(f.workerFixture, deps) })
	}
	run := newRunServiceUnderTest(t, f.workerFixture, repoAgents{pool: f.pool}, f.models, f.ragx.caller(t, f.logs), calls, adjust...)
	f.handler.Executor = run
	if !options.noWorker {
		f.startWorker(t)
	}
	chat := chatservice.NewChatService(chatservice.ChatDeps{
		Checks: run, Store: f.store, Config: f.cfg, Log: logger(t, f.logs),
		Jobs:    &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)},
		Control: f.bus,
		Stream: &runstream.Reader{Redis: f.redis, BlockTimeout: chatBlockTimeout, StatusCheck: f.cfg.RelayStatusCheck,
			Status: func(ctx context.Context, runID uuid.UUID) (convmodel.RunStatus, error) {
				row, err := f.store.RunStatus(ctx, runID)
				return row.Status, err
			}},
	})
	f.chatSvc = chat
	router := httpx.NewRouter(httpx.NewSlogErrorLogger(logger(t, f.logs)), httpx.LogAccess(logger(t, f.logs)))
	router.Use(f.identity)
	controller := chatcontroller.NewChatController(chat, config.HTTPConfig{
		MaxBodyBytes: testMaxBodyBytes, RequestTimeout: time.Minute, EventStreamHeartbeat: time.Second, EventStreamWriteTimeout: 2 * time.Second,
	}, testMaxBodyBytes)
	router.POST("/api/v1/orgs/:orgId/chat", controller.HandleChat)
	router.POST("/api/v1/orgs/:orgId/runs/:runId/stop", controller.HandleStopRun)
	steer := chatservice.NewSteerService(f.store, f.bus, f.cfg, logger(t, f.logs))
	router.POST("/api/v1/orgs/:orgId/runs/:runId/steer", chatcontroller.NewSteerController(steer, testMaxBodyBytes).HandleSteer)
	f.router = router
	f.server = httptest.NewServer(router)
	t.Cleanup(f.server.Close)
	return f
}

// startWorker consumes chat.runs with the real consumer and handler until the test ends.
func (f *chatHTTPFixture) startWorker(t *testing.T) {
	t.Helper()
	consumer := f.chatRunsConsumer(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = consumer.Run(ctx, f.handler.Handle)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// identity stands in for RequireSession and RequireOrg: the fixture's user and org unless a test names others.
func (f *chatHTTPFixture) identity(c *gin.Context) {
	user, org := f.user, testOrgID
	if sent := c.GetHeader(headerTestUser); sent != "" {
		user = uuid.MustParse(sent)
	}
	if sent := c.GetHeader(headerTestOrg); sent != "" {
		org = sent
	}
	c.Request = c.Request.WithContext(authmiddleware.WithUser(tenant.WithID(c.Request.Context(), org), authmodel.User{ID: user}))
	c.Next()
}

func (f *chatHTTPFixture) submitBody(conversation uuid.UUID, text string) string {
	return fmt.Sprintf(`{"id":%q,"agentId":%q,"trigger":"submit-message","message":{"id":%q,"role":"user","parts":[{"type":"text","text":%q}]}}`,
		conversation, f.agent, "u-"+uuid.NewString(), text)
}

func (f *chatHTTPFixture) regenerateBody(messageID string) string {
	return fmt.Sprintf(`{"id":%q,"trigger":"regenerate-message","messageId":%q}`, f.conv, messageID)
}

// post sends one request to the chat route; headers are optional name, value pairs.
func (f *chatHTTPFixture) post(ctx context.Context, t *testing.T, path, body string, headers ...string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.server.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	return res
}

func (f *chatHTTPFixture) chat(ctx context.Context, t *testing.T, body string, headers ...string) *http.Response {
	t.Helper()
	return f.post(ctx, t, fmt.Sprintf(chatPathFormat, testOrgID), body, headers...)
}

func (f *chatHTTPFixture) stop(t *testing.T, runID string, headers ...string) *http.Response {
	t.Helper()
	return f.post(context.Background(), t, fmt.Sprintf(stopPathFormat, testOrgID, runID), "", headers...)
}

// steer posts one steer text for runID to the org's steer route; headers are optional name, value pairs.
func (f *chatHTTPFixture) steer(t *testing.T, runID, text string, headers ...string) *http.Response {
	t.Helper()
	body, err := json.Marshal(map[string]string{"text": text})
	require.NoError(t, err)
	return f.post(context.Background(), t, fmt.Sprintf(steerPathFormat, testOrgID, runID), string(body), headers...)
}

// sseNext returns the next data payload, skipping heartbeats; "" at the end of the stream.
func sseNext(t *testing.T, reader *bufio.Reader) string {
	t.Helper()
	for {
		line, err := reader.ReadString('\n')
		if err == io.EOF {
			return ""
		}
		require.NoError(t, err)
		if payload, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "data: "); ok {
			return payload
		}
	}
}

func sseType(payload string) string {
	var chunk struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal([]byte(payload), &chunk)
	return chunk.Type
}

func sseField(t *testing.T, payload, field string) string {
	t.Helper()
	var object map[string]any
	require.NoError(t, json.Unmarshal([]byte(payload), &object))
	value, _ := object[field].(string)
	return value
}

// sseUntil reads chunks until one of the wanted type (or the literal payload) arrives; it returns what it read.
func sseUntil(t *testing.T, reader *bufio.Reader, want string) (string, []string) {
	t.Helper()
	var seen []string
	for {
		payload := sseNext(t, reader)
		if payload == "" {
			return "", seen
		}
		seen = append(seen, payload)
		if sseType(payload) == want || payload == want {
			return payload, seen
		}
	}
}

func (f *chatHTTPFixture) runStatuses(t *testing.T) []string {
	t.Helper()
	// started_at alone can tie or invert between a parked run and the run resumed from it (both are now() of
	// their own transaction), so a resumed run is ordered after its parent by chain depth, not by clock.
	rows, err := f.pool.Query(context.Background(), `
		WITH RECURSIVE chain AS (
			SELECT id, status, started_at AS root_started, 0 AS depth FROM runs
			WHERE conversation_id = $1 AND resumed_from_run_id IS NULL
			UNION ALL
			SELECT r.id, r.status, c.root_started, c.depth + 1 FROM runs r JOIN chain c ON r.resumed_from_run_id = c.id)
		SELECT status FROM chain ORDER BY root_started, depth, id`, f.conv)
	require.NoError(t, err)
	defer rows.Close()
	var statuses []string
	for rows.Next() {
		var status string
		require.NoError(t, rows.Scan(&status))
		statuses = append(statuses, status)
	}
	require.NoError(t, rows.Err())
	return statuses
}

func (f *chatHTTPFixture) waitForRunStatuses(t *testing.T, want ...string) {
	t.Helper()
	defer func() {
		if t.Failed() {
			t.Logf("wanted run statuses %v; got %v; fixture logs:\n%s", want, f.runStatuses(t), logText(f.logs))
		}
	}()
	require.Eventually(t, func() bool { return strings.Join(f.runStatuses(t), ",") == strings.Join(want, ",") },
		chatEventuallyFor, chatEventuallyGap, "run statuses of the conversation")
}

func (f *chatHTTPFixture) assistantMessage(t *testing.T) (id, parts string) {
	t.Helper()
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT id, parts::text FROM messages WHERE conversation_id = $1 AND role = 'assistant' ORDER BY seq DESC LIMIT 1`, f.conv).Scan(&id, &parts))
	return id, parts
}

func (f *chatHTTPFixture) messageCount(t *testing.T) int {
	t.Helper()
	return countRows(t, f.pool, `SELECT count(*) FROM messages WHERE conversation_id = $1`, f.conv)
}

func searchTurn() genkitxtest.Turn {
	return genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "kb_search", Arguments: `{"query":"hoàn tiền"}`}}}
}
