package integration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composiorepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/repository"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/vault"
)

const composioExecuteInput = `{"tools":[{"tool_slug":"GITHUB_GET_THE_AUTHENTICATED_USER","arguments":{}}]}`

// newComposioApprovalFixture is the approval path of a Composio tool on real Postgres and Redis: the chat route, the
// worker with the real run caller, a scripted model, and the fake Composio. COMPOSIO_MULTI_EXECUTE_TOOL is `ask` (OD-2).
func newComposioApprovalFixture(t *testing.T) (*chatHTTPFixture, *fakeComposio) {
	t.Helper()
	fake := newFakeComposio(t)
	host := strings.TrimPrefix(fake.URL, "http://")
	f := newChatHTTPFixture(t, chatHTTPOptions{runDeps: func(wf *workerFixture, deps *chatservice.RunDeps) {
		key := make([]byte, 32)
		_, _ = rand.Read(key)
		cipher, err := vault.NewCipher("v1", base64.StdEncoding.EncodeToString(key))
		require.NoError(t, err)
		mcpCfg := config.MCPConfig{ConnectTimeout: 2 * time.Second, ToolTimeout: chatMCPTimeout, MaxResponseBytes: 1 << 20, ListMaxPages: 5, PrivateAllowlist: []string{host}}
		composioCfg := config.ComposioConfig{BaseURL: fake.URL, Timeout: 5 * time.Second, MaxToolkits: composioMaxToolkit}
		guarded, err := outbound.NewGuardedClient(composioclient.GuardConfig(composioCfg, mcpCfg.PrivateAllowlist))
		require.NoError(t, err)
		dialer := mcpx.NewDialer(nil, mcpCfg, nil)
		tools, sources := customapprepository.NewToolRepo(), customapprepository.NewAgentSourceRepo()
		transactor := postgres.NewTransactor(wf.pool)
		svc := composioservice.NewComposioService(composiorepository.NewComposioRepo(), tools, vault.NewStore(cipher),
			composioclient.NewComposioRESTClient(guarded, composioCfg, logger(t, wf.logs)), transactor, audit.NewWriter(), composioMaxToolkit, logger(t, wf.logs),
			composioservice.WithSync(tools, composioclient.NewToolLister(dialer), time.Now))
		require.NoError(t, svc.SetKey(wf.ctx, composioRunKey))
		_, err = svc.SetToolkits(wf.ctx, []string{"github"})
		require.NoError(t, err)
		_, err = svc.Refresh(wf.ctx)
		require.NoError(t, err)
		settings, err := svc.Settings(wf.ctx)
		require.NoError(t, err)
		appCfg := config.CustomAppConfig{ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout, ToolCallsPageLimit: appToolCallsPage, ToolCallsPageMax: appToolCallsPage}
		apps := customappservice.NewAppService(customapprepository.NewAppRepo(), tools, sources, customapprepository.NewToolCallRepo(),
			repoAgentReader{pool: wf.pool, repo: agentrepository.NewAgentRepo()}, transactor, audit.NewWriter(), appCfg,
			func() int { return appToolKBTools }, appToolMaxTools, time.Now)
		require.NoError(t, apps.SetAgentSources(wf.ctx, wf.agent, []uuid.UUID{*settings.SourceID}))
		callLog := calllog.New(logger(t, wf.logs), nil, config.LLMLogConfig{})
		factory := mcpclient.NewRunCallerFactory(dialer, nil, nil, nil, chatMCPOutputCap, callLog, logger(t, wf.logs), mcpclient.WithComposio(svc))
		deps.ExternalTools, deps.ExternalCalls, deps.Audit, deps.AuditDB, deps.ApprovalTTL = apps, mcpRunCallerFactory{factory}, audit.NewWriter(), wf.pool, parkTTL
	}})
	f.models.noFast = true
	return f, fake
}

func parkComposioRun(t *testing.T, f *chatHTTPFixture) (messageID, approvalID string) {
	t.Helper()
	f.llm.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: mcpApprovalCallID, Name: composiomodel.ToolMultiExecute, Arguments: composioExecuteInput}}, InputTokens: 50, OutputTokens: 5})
	res := f.chat(context.Background(), t, f.submitBody(f.conv, "Lấy hồ sơ GitHub của tôi."))
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	chunks := readStream(t, res)
	request := firstOfType(t, chunks, "tool-approval-request")
	f.waitForRunStatuses(t, "awaiting_approval")
	return sseField(t, firstOfType(t, chunks, "start"), "messageId"), sseField(t, request, "approvalId")
}

func composioContinuationBody(f *chatHTTPFixture, messageID, approvalID string, approved bool) string {
	return strings.Replace(continuationBody(f.conv, messageID, approvalID, approved, ""), "app_sample_create_note", composiomodel.ToolMultiExecute, 1)
}

func TestChatApproval_ComposioExecuteParksThenRunsOnApprovalAndAuditsAsComposio(t *testing.T) {
	f, fake := newComposioApprovalFixture(t)
	messageID, approvalID := parkComposioRun(t, f)
	require.Empty(t, fake.called(), "an ask tool never runs before approval (OD-2)")
	f.llm.Push(genkitxtest.Turn{Text: "Đây là hồ sơ.", InputTokens: 60, OutputTokens: 6})

	res := f.chat(context.Background(), t, composioContinuationBody(f, messageID, approvalID, true))
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusOK, res.StatusCode)
	_ = readStream(t, res)
	f.waitForRunStatuses(t, "resumed", "completed")
	require.Equal(t, []string{composiomodel.ToolMultiExecute}, fake.called())
	var source, tool, status, toolkits string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'source', metadata->>'tool', metadata->>'status', metadata->>'toolkits'
		FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`, approvalID).Scan(&source, &tool, &status, &toolkits))
	require.Equal(t, "composio", source)
	require.Equal(t, composiomodel.ToolMultiExecute, tool)
	require.Equal(t, "success", status)
	require.JSONEq(t, `["github"]`, toolkits)
}

// A deny on a parked run writes the row of a call that never ran; it says `composio` like the run's own rows (R20).
func TestChatApproval_ComposioDenyRowSaysComposio(t *testing.T) {
	f, fake := newComposioApprovalFixture(t)
	messageID, approvalID := parkComposioRun(t, f)
	f.llm.Push(genkitxtest.Turn{Text: "Bạn đã từ chối.", InputTokens: 60, OutputTokens: 6})
	res := f.chat(context.Background(), t, composioContinuationBody(f, messageID, approvalID, false))
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	_ = readStream(t, res)
	f.waitForRunStatuses(t, "resumed", "completed")

	var source, status, toolkits string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'source', metadata->>'status', COALESCE(metadata->>'toolkits', '')
		FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`, approvalID).Scan(&source, &status, &toolkits))
	require.Equal(t, "composio", source)
	require.Equal(t, "denied", status)
	require.JSONEq(t, `["github"]`, toolkits)
	require.Empty(t, fake.called())
}

// A Stop on a parked run writes the same kind of row: before 3b.5-3 a Composio source was unknown to the store and the
// row fell back to `app`.
func TestChatApproval_ComposioStopRowSaysComposio(t *testing.T) {
	f, fake := newComposioApprovalFixture(t)
	_, approvalID := parkComposioRun(t, f)
	var runID uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM runs WHERE conversation_id = $1 AND status = 'awaiting_approval'`, f.conv).Scan(&runID))

	res := f.stop(t, runID.String())
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusAccepted, res.StatusCode)

	var source, status, tool, toolkits string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'source', metadata->>'status', metadata->>'tool', COALESCE(metadata->>'toolkits', '')
		FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`, approvalID).Scan(&source, &status, &tool, &toolkits))
	require.Equal(t, "composio", source)
	require.Equal(t, "cancelled", status)
	require.Equal(t, composiomodel.ToolMultiExecute, tool)
	require.JSONEq(t, `["github"]`, toolkits)
	require.Empty(t, fake.called())
}
