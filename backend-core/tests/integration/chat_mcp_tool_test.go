package integration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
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
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	chatMCPSlug      = "notes"
	chatMCPTimeout   = 5 * time.Second
	chatMCPOutputCap = 4096
	chatMCPTimeText  = "It is midnight UTC."
)

// chatMCPServer is an in-process go-sdk MCP server with a read-only get_time and a failing explode tool; every
// tools/call it receives is recorded together with the X-Request-Id header it carried (there must be none).
type chatMCPServer struct {
	*httptest.Server
	mu        sync.Mutex
	calls     []string
	requestID []string
}

func newChatMCPServer(t *testing.T) *chatMCPServer {
	t.Helper()
	s := &chatMCPServer{}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "notes", Version: "1"}, nil)
		server.AddTool(mcpTool("get_time", "The time", &mcp.ToolAnnotations{ReadOnlyHint: true}), func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			s.record(req.Params.Name)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: chatMCPTimeText}}, StructuredContent: map[string]any{"time": "00:00"}}, nil
		})
		server.AddTool(mcpTool("explode", "Always fails", &mcp.ToolAnnotations{ReadOnlyHint: true}), func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			s.record(req.Params.Name)
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "boom"}}}, nil
		})
		return server
	}, nil)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requestID = append(s.requestID, r.Header.Get("X-Request-Id"))
		s.mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *chatMCPServer) record(tool string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, tool)
}

func (s *chatMCPServer) called() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// chatMCPRun wires the real registry, sync, run caller and run loop around one in-process MCP server and one scripted
// model, enables the server's tools for the Agent and runs one turn through the real worker handler.
func runChatMCPTurn(t *testing.T, f *workerFixture, server *chatMCPServer, turns ...genkitxtest.Turn) (runStatus string, provider *genkitxtest.OpenAIServer, logs *logBuffer) {
	t.Helper()
	host := strings.TrimPrefix(server.URL, "http://")
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
	require.NoError(t, err)
	mcpCfg := config.MCPConfig{ConnectTimeout: 2 * time.Second, ToolTimeout: chatMCPTimeout, MaxResponseBytes: 1 << 20, ListMaxPages: 5, PrivateAllowlist: []string{host}}
	transactor := postgres.NewTransactor(f.pool)
	servers, tools, sources := mcprepository.NewMCPServerRepo(), customapprepository.NewToolRepo(), customapprepository.NewAgentSourceRepo()
	registry := mcpservice.NewMCPServerService(servers, tools, sources, vault.NewStore(cipher), transactor, audit.NewWriter(), mcpCfg.PrivateAllowlist)
	dialer := mcpx.NewDialer(nil, mcpCfg, nil)
	syncer := mcpservice.NewMCPSyncService(servers, tools, mcpclient.NewMCPToolClient(dialer, registry, chatMCPTimeout, nil), transactor, audit.NewWriter(), time.Now)

	created, err := registry.Create(f.ctx, mcpmodel.ServerInput{Slug: chatMCPSlug, Name: "Notes", URL: server.URL + "/mcp", Transport: mcpx.TransportStreamableHTTP, AuthKind: mcpmodel.AuthNone})
	require.NoError(t, err)
	_, err = syncer.Refresh(f.ctx, created.ID)
	require.NoError(t, err)
	appCfg := config.CustomAppConfig{ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout, ToolCallsPageLimit: appToolCallsPage, ToolCallsPageMax: appToolCallsPage}
	apps := customappservice.NewAppService(customapprepository.NewAppRepo(), tools, sources, customapprepository.NewToolCallRepo(),
		repoAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}, transactor, audit.NewWriter(), appCfg,
		func() int { return appToolKBTools }, appToolMaxTools, time.Now)
	require.NoError(t, apps.SetAgentSources(f.ctx, f.agent, []uuid.UUID{created.SourceID}))
	offered, err := apps.OfferedExternalTools(f.ctx, f.agent)
	require.NoError(t, err)
	require.Len(t, offered, 2, "both read-only tools default to auto (R5) and are offered")
	for _, tool := range offered {
		require.Equal(t, appmodel.PolicyAuto, tool.Policy)
	}

	provider = genkitxtest.NewOpenAIServer(t, turns...)
	model := llmmodel.ResolvedModel{ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: provider.URL + "/api/v1", APIKey: "sk-test",
		KeyVersion: "v1", ModelRef: "test/chat", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools}, ProviderTenantID: tenant.PlatformID}
	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	factory := mcpclient.NewRunCallerFactory(dialer, registry, registry, chatMCPOutputCap, callLog, logger(t, f.logs))
	run := newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, newFakeRagx(t).caller(t, f.logs), callLog, func(deps *chatservice.RunDeps) {
		deps.ExternalTools, deps.ExternalCalls, deps.Audit, deps.AuditDB = apps, mcpRunCallerFactory{factory}, audit.NewWriter(), f.pool
	})
	f.handler.Executor = run

	ctx, _ := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-1", "Mấy giờ rồi?", "a-1"))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM runs WHERE id = $1`, started.ID).Scan(&runStatus))
	return runStatus, provider, f.logs
}

// mcpRunCallerFactory adapts the run caller to the chat's factory interface, as cmd/core does.
type mcpRunCallerFactory struct{ f *mcpclient.RunCallerFactory }

func (m mcpRunCallerFactory) NewRunCaller(ctx context.Context) chatservice.ExternalCaller {
	return m.f.NewRunCaller(ctx)
}

func TestChatMCPTool_RunCallsServerAuditsAndKeepsTheRequestIDAway(t *testing.T) {
	f := newWorkerFixture(t, nil)
	server := newChatMCPServer(t)

	status, provider, logs := runChatMCPTurn(t, f, server,
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "mcp_notes_get_time", Arguments: `{}`}}, InputTokens: 50, OutputTokens: 5},
		genkitxtest.Turn{Text: "Bây giờ là nửa đêm.", InputTokens: 120, OutputTokens: 12},
	)

	require.Equal(t, "completed", status)
	require.Equal(t, []string{"get_time"}, server.called(), "the server got its own tool name")
	server.mu.Lock()
	for _, id := range server.requestID {
		require.Empty(t, id, "R17: a third-party server never receives X-Request-Id")
	}
	server.mu.Unlock()

	var meta string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata::text FROM audit_events WHERE action = 'tool.call'`).Scan(&meta))
	for _, want := range []string{`"status": "success"`, `"source": "mcp"`, `"serverSlug": "notes"`, `"tool": "get_time"`, `"toolCallId": "call_1"`, `"channel": "app"`} {
		require.Contains(t, meta, want)
	}
	require.NotContains(t, meta, "midnight", "the audit row never holds the output")

	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, "output-available")
	require.Contains(t, parts, `"time": "00:00"`)
	require.GreaterOrEqual(t, len(provider.Requests()), 2)
	var offeredNames []string
	for _, entry := range provider.Requests()[0].Body["tools"].([]any) {
		offeredNames = append(offeredNames, entry.(map[string]any)["function"].(map[string]any)["name"].(string))
	}
	require.Contains(t, offeredNames, "mcp_notes_get_time", "the llm.call request carries the offered MCP tool")
	require.Contains(t, offeredNames, "mcp_notes_explode")
	read := toolResponseOf(t, provider.Requests()[1].Body, "call_1")
	require.Contains(t, read, `<tool_output name="mcp_notes_get_time">`)
	require.Contains(t, read, chatMCPTimeText)
	require.Equal(t, 1, strings.Count(read, "<tool_output"))

	mcpLines := logs.find(t, "mcp call")
	require.Len(t, mcpLines, 1, "one mcp call line per call")
	require.Equal(t, "notes", mcpLines[0]["server"])
	require.Equal(t, "get_time", mcpLines[0]["tool"])
	require.Equal(t, "ok", mcpLines[0]["status"])
	require.NotEmpty(t, mcpLines[0]["request_id"], "the boundary line carries the run's request id")
	var toolLine map[string]any
	for _, line := range logs.find(t, "tool.call") {
		if line["app"] == "notes" {
			toolLine = line
		}
	}
	require.NotNil(t, toolLine, "tool.call line of the MCP call")
	require.Equal(t, "success", toolLine["outcome"])
}

func TestChatMCPTool_IsErrorIsAnErrorStationNotAFailedRun(t *testing.T) {
	f := newWorkerFixture(t, nil)
	server := newChatMCPServer(t)

	status, provider, _ := runChatMCPTurn(t, f, server,
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "mcp_notes_explode", Arguments: `{}`}}},
		genkitxtest.Turn{Text: "Công cụ bị lỗi."},
	)

	require.Equal(t, "completed", status, "R9: a failing MCP tool never ends the run")
	var meta string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata::text FROM audit_events WHERE action = 'tool.call'`).Scan(&meta))
	require.Contains(t, meta, `"status": "error"`)
	require.Contains(t, meta, `"errorCode": "MCP_TOOL_FAILED"`)
	require.Contains(t, meta, `"source": "mcp"`)
	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, "output-error")
	require.Contains(t, parts, "MCP_TOOL_FAILED")
	// A failed call is answered with an error object (code, message, hint), not a <tool_output> string.
	var read string
	for _, m := range provider.Requests()[1].Body["messages"].([]any) {
		if message := m.(map[string]any); message["role"] == "tool" && message["tool_call_id"] == "call_1" {
			read, _ = message["content"].(string)
		}
	}
	require.Contains(t, read, "MCP_TOOL_FAILED")
	require.Contains(t, read, "The tool failed; continue without its result.")
}
