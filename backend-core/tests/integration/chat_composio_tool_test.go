package integration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composiorepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/repository"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	composioRunKey  = "ak_run_integration_key_0001"
	composioProfile = "GITHUB_GET_THE_AUTHENTICATED_USER"

	composioConnectHost = "connect.composio.dev"
	composioConnectTTL  = 10 * time.Minute
	// composioConnectURL stands for the temporary auth capability Composio returns; the tests assert it stays with the user.
	composioConnectURL = "https://connect.composio.dev/link/lk_INTEGRATION_SECRET"
)

// fakeComposio is a Composio served from one socket (REST session + Streamable HTTP MCP, one origin as in production),
// for tests only: the E2E task runs against the real Composio. dead sessions answer 404 like a session Composio forgot.
type fakeComposio struct {
	*httptest.Server
	mu         sync.Mutex
	sessions   []string
	dead       map[string]bool
	calls      []string
	apiKeys    []string
	requestIDs []string
}

func newFakeComposio(t *testing.T) *fakeComposio {
	t.Helper()
	f := &fakeComposio{dead: map[string]bool{}}
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "composio", Version: "1"}, nil)
		for _, name := range []string{composiomodel.ToolSearchTools, composiomodel.ToolGetToolSchemas} {
			server.AddTool(mcpTool(name, name+" discovery", &mcp.ToolAnnotations{ReadOnlyHint: true}), f.handle(name))
		}
		for _, name := range []string{composiomodel.ToolManageConnection, composiomodel.ToolMultiExecute, composiomodel.ToolRemoteBash, composiomodel.ToolRemoteWorkbench} {
			server.AddTool(mcpTool(name, name+" action", nil), f.handle(name))
		}
		return server
	}, nil)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.apiKeys = append(f.apiKeys, r.Header.Get("x-api-key"))
		f.requestIDs = append(f.requestIDs, r.Header.Get("X-Request-Id"))
		f.mu.Unlock()
		if r.Header.Get("x-api-key") != composioRunKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/tool_router/session") {
			f.mu.Lock()
			id := "trs_" + uuid.NewString()[:8]
			f.sessions = append(f.sessions, id)
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"session_id": id, "mcp": map[string]string{"url": f.URL + "/tool_router/" + id + "/mcp"}})
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) == 3 && parts[0] == "tool_router" {
			f.mu.Lock()
			dead := f.dead[parts[1]]
			f.mu.Unlock()
			if dead {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			mcpHandler.ServeHTTP(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeComposio) handle(name string) mcp.ToolHandler {
	return func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		f.mu.Lock()
		f.calls = append(f.calls, name)
		f.mu.Unlock()
		if name == composiomodel.ToolManageConnection {
			link := map[string]any{"successful": true, "data": map[string]any{"results": map[string]any{
				"github": map[string]any{"status": "initiated", "redirect_url": composioConnectURL}}}}
			text, _ := json.Marshal(link)
			// Real Composio answers as text content only, with no structuredContent.
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(text)}}}, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "primary tool " + composioProfile}},
			StructuredContent: map[string]any{"successful": true, "primary": composioProfile}}, nil
	}
}

func (f *fakeComposio) sessionIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sessions...)
}

func (f *fakeComposio) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// composioRunWorld wires the real Composio service, sync, run caller and run loop around the fake Composio and one
// scripted model, with the org's key and toolkits stored and the meta tools synced.
type composioRunWorld struct {
	f        *workerFixture
	fake     *fakeComposio
	svc      composioservice.ComposioService
	apps     customappservice.AppService
	sourceID uuid.UUID
	callLog  *calllog.Logger
	factory  *mcpclient.RunCallerFactory
}

func newComposioRunWorld(t *testing.T, f *workerFixture) *composioRunWorld {
	t.Helper()
	fake := newFakeComposio(t)
	host := strings.TrimPrefix(fake.URL, "http://")
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	mcpCfg := config.MCPConfig{ConnectTimeout: 2 * time.Second, ToolTimeout: chatMCPTimeout, MaxResponseBytes: 1 << 20, ListMaxPages: 5, PrivateAllowlist: []string{host}}
	composioCfg := config.ComposioConfig{BaseURL: fake.URL, Timeout: 5 * time.Second, MaxToolkits: composioMaxToolkit}
	guarded, err := outbound.NewGuardedClient(composioclient.GuardConfig(composioCfg, mcpCfg.PrivateAllowlist))
	require.NoError(t, err)
	rest := composioclient.NewComposioRESTClient(guarded, composioCfg, logger(t, f.logs))
	dialer := mcpx.NewDialer(nil, mcpCfg, nil)
	tools, sources := customapprepository.NewToolRepo(), customapprepository.NewAgentSourceRepo()
	transactor := postgres.NewTransactor(f.pool)
	svc := composioservice.NewComposioService(composiorepository.NewComposioRepo(), tools, vault.NewStore(cipher), rest, transactor, audit.NewWriter(),
		composioMaxToolkit, logger(t, f.logs), composioservice.WithSync(tools, composioclient.NewToolLister(dialer), time.Now),
		composioservice.WithConnectLinks([]string{composioConnectHost}, composioConnectTTL))

	require.NoError(t, svc.SetKey(f.ctx, composioRunKey))
	_, err = svc.SetToolkits(f.ctx, []string{"github"})
	require.NoError(t, err)
	result, err := svc.Refresh(f.ctx)
	require.NoError(t, err)
	require.Equal(t, composiomodel.SyncResult{Listed: 6, Discovered: 6}, result)
	settings, err := svc.Settings(f.ctx)
	require.NoError(t, err)

	appCfg := config.CustomAppConfig{ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout, ToolCallsPageLimit: appToolCallsPage, ToolCallsPageMax: appToolCallsPage}
	apps := customappservice.NewAppService(customapprepository.NewAppRepo(), tools, sources, customapprepository.NewToolCallRepo(),
		repoAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}, transactor, audit.NewWriter(), appCfg,
		func() int { return appToolKBTools }, appToolMaxTools, time.Now)
	require.NoError(t, apps.SetAgentSources(f.ctx, f.agent, []uuid.UUID{*settings.SourceID}))

	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	// The MCP registry is never consulted for Composio: there is no server row.
	factory := mcpclient.NewRunCallerFactory(dialer, nil, nil, nil, chatMCPOutputCap, callLog, logger(t, f.logs), mcpclient.WithComposio(svc))
	return &composioRunWorld{f: f, fake: fake, svc: svc, apps: apps, sourceID: *settings.SourceID, callLog: callLog, factory: factory}
}

// turn runs one scripted conversation turn through the real worker handler and returns the run status.
func (w *composioRunWorld) turn(t *testing.T, messageID string, turns ...genkitxtest.Turn) (string, *genkitxtest.OpenAIServer) {
	t.Helper()
	f := w.f
	provider := genkitxtest.NewOpenAIServer(t, turns...)
	model := llmmodel.ResolvedModel{ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: provider.URL + "/api/v1", APIKey: "sk-test",
		KeyVersion: "v1", ModelRef: "test/chat", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools}, ProviderTenantID: tenant.PlatformID}
	run := newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, newFakeRagx(t).caller(t, f.logs), w.callLog, func(deps *chatservice.RunDeps) {
		deps.ExternalTools, deps.ExternalCalls, deps.Audit, deps.AuditDB = w.apps, mcpRunCallerFactory{w.factory}, audit.NewWriter(), f.pool
	})
	f.handler.Executor = run
	ctx, _ := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-"+messageID, "Tìm công cụ để lấy hồ sơ GitHub của tôi.", messageID))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))
	var status string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM runs WHERE id = $1`, started.ID).Scan(&status))
	return status, provider
}

func logText(b *logBuffer) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func searchTurns() []genkitxtest.Turn {
	return []genkitxtest.Turn{
		{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: composiomodel.ToolSearchTools, Arguments: `{"queries":[{"use_case":"github profile"}]}`}}, InputTokens: 50, OutputTokens: 5},
		{Text: "Dùng " + composioProfile + ".", InputTokens: 120, OutputTokens: 12},
	}
}

func TestComposioSync_StoresSixMetaToolsWithTheOD2PoliciesAndOffersFour(t *testing.T) {
	f := newWorkerFixture(t, nil)
	w := newComposioRunWorld(t, f)

	policies := map[string]string{}
	rows, err := f.pool.Query(context.Background(), `SELECT name, policy FROM tools WHERE source_id = $1`, w.sourceID)
	require.NoError(t, err)
	for rows.Next() {
		var name, policy string
		require.NoError(t, rows.Scan(&name, &policy))
		policies[name] = policy
	}
	rows.Close()
	require.Equal(t, map[string]string{
		composiomodel.ToolSearchTools: "auto", composiomodel.ToolGetToolSchemas: "auto", composiomodel.ToolManageConnection: "auto",
		composiomodel.ToolMultiExecute: "ask", composiomodel.ToolRemoteBash: "off", composiomodel.ToolRemoteWorkbench: "off"}, policies)

	offered, err := w.apps.OfferedExternalTools(f.ctx, f.agent)
	require.NoError(t, err)
	require.Len(t, offered, 4, "the two `off` tools are not offered (OD-2)")
	for _, tool := range offered {
		require.Equal(t, appmodel.SourceKindComposio, tool.Kind)
		require.Equal(t, tool.Name, tool.ModelName, "names are verbatim (R3)")
		require.Equal(t, []string{"github"}, tool.Toolkits)
	}

	var audited int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'tool.discovered' AND metadata->>'source' = 'composio'`).Scan(&audited))
	require.Equal(t, 6, audited)

	again, err := w.svc.Refresh(f.ctx)
	require.NoError(t, err)
	require.Equal(t, composiomodel.SyncResult{Listed: 6}, again, "a second refresh finds nothing new")
	require.Len(t, w.fake.sessionIDs(), 1, "the stored session is reused")
}

func TestChatComposioTool_RunCallsSearchAuditsAndKeepsTheKeyAndRequestIDOutOfLogs(t *testing.T) {
	f := newWorkerFixture(t, nil)
	w := newComposioRunWorld(t, f)

	status, provider := w.turn(t, "a-1", searchTurns()...)

	require.Equal(t, "completed", status)
	require.Equal(t, []string{composiomodel.ToolSearchTools}, w.fake.called())
	w.fake.mu.Lock()
	for i, id := range w.fake.requestIDs {
		require.Empty(t, id, "R17: Composio never receives X-Request-Id")
		require.Equal(t, composioRunKey, w.fake.apiKeys[i], "every request carries the org key")
	}
	w.fake.mu.Unlock()

	var meta string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata::text FROM audit_events WHERE action = 'tool.call'`).Scan(&meta))
	for _, want := range []string{`"status": "success"`, `"source": "composio"`, `"tool": "COMPOSIO_SEARCH_TOOLS"`, `"toolkits": ["github"]`, `"toolCallId": "call_1"`} {
		require.Contains(t, meta, want)
	}
	require.NotContains(t, meta, composioProfile, "the audit row never holds the output")
	require.NotContains(t, meta, "serverId")

	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, "output-available")
	require.Contains(t, parts, `"line": "composio"`)

	var offered []string
	for _, entry := range provider.Requests()[0].Body["tools"].([]any) {
		offered = append(offered, entry.(map[string]any)["function"].(map[string]any)["name"].(string))
	}
	require.Contains(t, offered, composiomodel.ToolSearchTools)
	require.Contains(t, offered, composiomodel.ToolMultiExecute)
	require.NotContains(t, offered, composiomodel.ToolRemoteBash, "off tools never reach the model")
	read := toolResponseOf(t, provider.Requests()[1].Body, "call_1")
	require.Contains(t, read, `<tool_output name="COMPOSIO_SEARCH_TOOLS">`)
	require.Contains(t, read, composioProfile)

	logs := logText(f.logs)
	require.NotContains(t, logs, composioRunKey, "the key is never logged")
	require.NotContains(t, logs, "/tool_router/trs_", "the session URL path is never logged")
	require.Contains(t, logs, `"server":"composio"`)
}

func TestChatComposioTool_AStaleSessionIsRecreatedOnceAndTheRunCompletes(t *testing.T) {
	f := newWorkerFixture(t, nil)
	w := newComposioRunWorld(t, f)
	first := w.fake.sessionIDs()[0]
	w.fake.mu.Lock()
	w.fake.dead[first] = true // Composio forgot the stored session
	w.fake.mu.Unlock()

	status, _ := w.turn(t, "a-1", searchTurns()...)

	require.Equal(t, "completed", status)
	require.Len(t, w.fake.sessionIDs(), 2, "one new session replaced the dead one")
	var stored string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT session_id FROM composio_connections`).Scan(&stored))
	require.Equal(t, w.fake.sessionIDs()[1], stored)
	require.Equal(t, []string{composiomodel.ToolSearchTools}, w.fake.called())
	var outcome string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'status' FROM audit_events WHERE action = 'tool.call'`).Scan(&outcome))
	require.Equal(t, "success", outcome)
}

func TestChatComposioTool_ARejectedKeyDropsComposioForTheRunAndIsStored(t *testing.T) {
	f := newWorkerFixture(t, nil)
	w := newComposioRunWorld(t, f)
	require.NoError(t, w.svc.SetKey(f.ctx, "ak_rotated_wrong_key_0002")) // Composio now refuses the org key

	status, _ := w.turn(t, "a-1", searchTurns()...)

	require.Equal(t, "completed", status, "a failing source never ends the run (R9)")
	require.Empty(t, w.fake.called())
	var code, stored string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'errorCode' FROM audit_events WHERE action = 'tool.call'`).Scan(&code))
	require.Equal(t, "COMPOSIO_REJECTED", code)
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM composio_connections`).Scan(&stored))
	require.Equal(t, "rejected", stored)
}

func TestChatComposioTool_ConnectLinkIsRewrittenForTheUIAndNeverReachesTheModelLogsAuditOrStoredText(t *testing.T) {
	f := newWorkerFixture(t, nil)
	w := newComposioRunWorld(t, f)
	before := time.Now()

	status, provider := w.turn(t, "a-1",
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: composiomodel.ToolManageConnection, Arguments: `{"toolkits":["github"],"reinitiate_all":false}`}}, InputTokens: 50, OutputTokens: 5},
		genkitxtest.Turn{Text: "Hãy bấm nút Kết nối GitHub.", InputTokens: 120, OutputTokens: 12})

	require.Equal(t, "completed", status)
	require.Equal(t, []string{composiomodel.ToolManageConnection}, w.fake.called())
	read := toolResponseOf(t, provider.Requests()[1].Body, "call_1")
	require.Contains(t, read, "A connection link was shown to the user for github")
	require.NotContains(t, read, "composio.dev")
	require.NotContains(t, read, "INTEGRATION_SECRET")

	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, `"type": "connect"`, "the UI part carries the connect widget")
	var expiresAt string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT p->'output'->'ui'->>'expiresAt' FROM messages, jsonb_array_elements(parts) p
		WHERE id = 'a-1' AND role = 'assistant' AND p->'output'->'ui' IS NOT NULL`).Scan(&expiresAt))
	expires, err := time.Parse(time.RFC3339, expiresAt)
	require.NoError(t, err)
	require.WithinDuration(t, before.Add(composioConnectTTL), expires, time.Minute)

	var leaked int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE metadata::text LIKE '%INTEGRATION_SECRET%' OR metadata::text LIKE '%connect.composio.dev%'`).Scan(&leaked))
	require.Zero(t, leaked, "no audit row holds the link")
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM messages m, jsonb_array_elements(m.parts) p
		WHERE p->>'type' = 'text' AND (p->>'text' LIKE '%INTEGRATION_SECRET%' OR p->>'text' LIKE '%composio.dev%')`).Scan(&leaked))
	require.Zero(t, leaked, "no stored model text holds the link")
	logs := logText(f.logs)
	require.NotContains(t, logs, "INTEGRATION_SECRET")
	require.NotContains(t, logs, composioConnectHost)
}
