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
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/repository"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const (
	mcpApprovalCallID = "call_1"
	mcpApprovalSlug   = "notes"
	mcpNoteText       = `{"text":"Mua sữa"}`
)

// mcpNotesServer is an in-process MCP server whose add_note is a write: no read-only hint, so it syncs as `ask` (R5).
type mcpNotesServer struct {
	*httptest.Server
	mu    sync.Mutex
	notes []string
}

func newMCPNotesServer(t *testing.T) *mcpNotesServer {
	t.Helper()
	s := &mcpNotesServer{}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "notes", Version: "1"}, nil)
		tool := &mcp.Tool{Name: "add_note", Description: "Add a note", InputSchema: map[string]any{"type": "object",
			"properties": map[string]any{"text": map[string]any{"type": "string"}}, "required": []string{"text"}, "additionalProperties": false}}
		server.AddTool(tool, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			s.mu.Lock()
			s.notes = append(s.notes, string(req.Params.Arguments))
			s.mu.Unlock()
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "saved"}}, StructuredContent: map[string]any{"id": "n1"}}, nil
		})
		return server
	}, nil)
	s.Server = httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return s
}

func (s *mcpNotesServer) saved() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.notes...)
}

// newMCPApprovalFixture is the approval path of an MCP tool on real Postgres and Redis: the chat route, the worker
// running the real loop with the real run caller, a scripted model, and a real MCP server whose only tool is `ask`.
func newMCPApprovalFixture(t *testing.T) (*chatHTTPFixture, *mcpNotesServer) {
	t.Helper()
	server := newMCPNotesServer(t)
	host := strings.TrimPrefix(server.URL, "http://")
	f := newChatHTTPFixture(t, chatHTTPOptions{runDeps: func(wf *workerFixture, deps *chatservice.RunDeps) {
		key := make([]byte, 32)
		_, _ = rand.Read(key)
		cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
		require.NoError(t, err)
		mcpCfg := config.MCPConfig{ConnectTimeout: 2 * time.Second, ToolTimeout: chatMCPTimeout, MaxResponseBytes: 1 << 20, ListMaxPages: 5, PrivateAllowlist: []string{host}}
		transactor := postgres.NewTransactor(wf.pool)
		servers, tools, sources := mcprepository.NewMCPServerRepo(), customapprepository.NewToolRepo(), customapprepository.NewAgentSourceRepo()
		registry := mcpservice.NewMCPServerService(servers, tools, sources, vault.NewStore(cipher), transactor, audit.NewWriter(), mcpCfg.PrivateAllowlist)
		dialer := mcpx.NewDialer(nil, mcpCfg, nil)
		syncer := mcpservice.NewMCPSyncService(servers, tools, mcpclient.NewMCPToolClient(dialer, registry, chatMCPTimeout, nil), transactor, audit.NewWriter(), time.Now)
		created, err := registry.Create(wf.ctx, mcpmodel.ServerInput{Slug: mcpApprovalSlug, Name: "Notes", URL: server.URL + "/mcp",
			Transport: mcpx.TransportStreamableHTTP, AuthKind: mcpmodel.AuthNone})
		require.NoError(t, err)
		_, err = syncer.Refresh(wf.ctx, created.ID)
		require.NoError(t, err)
		appCfg := config.CustomAppConfig{ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout, ToolCallsPageLimit: appToolCallsPage, ToolCallsPageMax: appToolCallsPage}
		apps := customappservice.NewAppService(customapprepository.NewAppRepo(), tools, sources, customapprepository.NewToolCallRepo(),
			repoAgentReader{pool: wf.pool, repo: agentrepository.NewAgentRepo()}, transactor, audit.NewWriter(), appCfg,
			func() int { return appToolKBTools }, appToolMaxTools, time.Now)
		require.NoError(t, apps.SetAgentSources(wf.ctx, wf.agent, []uuid.UUID{created.SourceID}))
		callLog := calllog.New(logger(t, wf.logs), nil, config.LLMLogConfig{})
		factory := mcpclient.NewRunCallerFactory(dialer, registry, registry, registry, chatMCPOutputCap, callLog, logger(t, wf.logs))
		deps.ExternalTools, deps.ExternalCalls, deps.Audit, deps.AuditDB, deps.ApprovalTTL = apps, mcpRunCallerFactory{factory}, audit.NewWriter(), wf.pool, parkTTL
	}})
	f.models.noFast = true
	return f, server
}

func parkMCPRun(t *testing.T, f *chatHTTPFixture) (messageID, approvalID string) {
	t.Helper()
	f.llm.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: mcpApprovalCallID, Name: "mcp_notes_add_note", Arguments: mcpNoteText}}, InputTokens: 50, OutputTokens: 5})
	res := f.chat(context.Background(), t, f.submitBody(f.conv, "thêm ghi chú: mua sữa"))
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	chunks := readStream(t, res)
	request := firstOfType(t, chunks, "tool-approval-request")
	f.waitForRunStatuses(t, "awaiting_approval")
	return sseField(t, firstOfType(t, chunks, "start"), "messageId"), sseField(t, request, "approvalId")
}

func mcpContinuationBody(f *chatHTTPFixture, messageID, approvalID string, approved bool) string {
	return strings.Replace(continuationBody(f.conv, messageID, approvalID, approved, ""), "app_sample_create_note", "mcp_notes_add_note", 1)
}

func TestChatApproval_MCPToolParkApproveResume(t *testing.T) {
	f, server := newMCPApprovalFixture(t)
	messageID, approvalID := parkMCPRun(t, f)
	require.Empty(t, server.saved(), "an ask tool never runs before approval")
	f.llm.Push(genkitxtest.Turn{Text: "Đã thêm ghi chú.", InputTokens: 60, OutputTokens: 6})

	res := f.chat(context.Background(), t, mcpContinuationBody(f, messageID, approvalID, true))
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusOK, res.StatusCode)
	types := streamTypes(readStream(t, res))
	require.Equal(t, []string{"start", "tool-approval-response", "tool-output-available"}, types[:3], "types: %v", types)
	f.waitForRunStatuses(t, "resumed", "completed")
	require.Len(t, server.saved(), 1)
	require.JSONEq(t, mcpNoteText, server.saved()[0], "the parked input, not the one the browser's part carried")
	var meta string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata::text FROM audit_events WHERE action = 'tool.call'`).Scan(&meta))
	for _, want := range []string{`"status": "success"`, `"source": "mcp"`, `"serverSlug": "notes"`, `"tool": "add_note"`, `"approvalId": "` + approvalID + `"`} {
		require.Contains(t, meta, want)
	}

	again := f.chat(context.Background(), t, mcpContinuationBody(f, messageID, approvalID, true))
	defer func() { _ = again.Body.Close() }()
	require.Equal(t, http.StatusConflict, again.StatusCode)
	require.Len(t, server.saved(), 1, "exactly one call")
}

func TestChatApproval_MCPToolDenyNeverCallsServer(t *testing.T) {
	f, server := newMCPApprovalFixture(t)
	messageID, approvalID := parkMCPRun(t, f)
	f.llm.Push(genkitxtest.Turn{Text: "Bạn đã từ chối.", InputTokens: 60, OutputTokens: 6})

	res := f.chat(context.Background(), t, mcpContinuationBody(f, messageID, approvalID, false))
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusOK, res.StatusCode)
	_ = readStream(t, res)
	f.waitForRunStatuses(t, "resumed", "completed")
	require.Empty(t, server.saved())
	var status, source string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'status', metadata->>'source' FROM audit_events WHERE action = 'tool.call'`).Scan(&status, &source))
	require.Equal(t, "denied", status)
	require.Equal(t, "mcp", source)
}

// A Stop on a parked run writes the row of the call that never ran; it names the MCP server like the run's own rows (R20).
func TestChatApproval_MCPToolStopRowNamesTheServer(t *testing.T) {
	f, server := newMCPApprovalFixture(t)
	_, approvalID := parkMCPRun(t, f)
	var runID uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM runs WHERE conversation_id = $1 AND status = 'awaiting_approval'`, f.conv).Scan(&runID))

	res := f.stop(t, runID.String())
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusAccepted, res.StatusCode)

	var source, slug, serverID, tool, status, wantServer string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'source', COALESCE(metadata->>'serverSlug', ''), COALESCE(metadata->>'serverId', ''),
		metadata->>'tool', metadata->>'status' FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`, approvalID).
		Scan(&source, &slug, &serverID, &tool, &status))
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id::text FROM mcp_servers WHERE slug = $1`, mcpApprovalSlug).Scan(&wantServer))
	require.Equal(t, "mcp", source)
	require.Equal(t, mcpApprovalSlug, slug)
	require.Equal(t, wantServer, serverID)
	require.Equal(t, "add_note", tool, "the server's own name, not mcp_notes_add_note")
	require.Equal(t, "cancelled", status)
	require.Empty(t, server.saved())
}

// "Always allow" on an MCP tool changes that tool's policy from ask to auto and nothing else (M3a OD-3, R16): the call
// still runs once with the parked input, and the audit row of the policy change names the tool.
func TestChatApproval_MCPToolAlwaysAllowSetsPolicyAutoOnly(t *testing.T) {
	f, server := newMCPApprovalFixture(t)
	messageID, approvalID := parkMCPRun(t, f)
	var before string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT policy || '|' || public::text || '|' || needs_review::text FROM tools WHERE name = 'add_note'`).Scan(&before))
	require.True(t, strings.HasPrefix(before, "ask|"), before)
	f.llm.Push(genkitxtest.Turn{Text: "Đã thêm ghi chú.", InputTokens: 60, OutputTokens: 6})
	body := strings.Replace(mcpContinuationBody(f, messageID, approvalID, true), `"approved":true`, `"approved":true,"reason":"always-allow"`, 1)

	res := f.chat(context.Background(), t, body)
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusOK, res.StatusCode)
	_ = readStream(t, res)
	f.waitForRunStatuses(t, "resumed", "completed")
	require.Len(t, server.saved(), 1)
	var after string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT policy || '|' || public::text || '|' || needs_review::text FROM tools WHERE name = 'add_note'`).Scan(&after))
	require.Equal(t, "auto"+strings.TrimPrefix(before, "ask"), after, "only the policy changed")
}
