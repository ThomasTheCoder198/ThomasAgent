package integration

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const approvalCallID = "call_1"

// approvalFixture is the whole approval path on real Postgres and Redis: the chat route, the worker running the real
// loop, a scripted model, and a real Custom App (signed calls, JWT check) whose only tool is `ask`.
type approvalFixture struct {
	*chatHTTPFixture
	app *sampleApp
}

func newApprovalFixture(t *testing.T) *approvalFixture {
	t.Helper()
	fake := newFakeRagx(t) // only for its token vector: the key the App verifies tokens with
	seed, err := base64.StdEncoding.DecodeString(fake.vector.Keys[0].PrivateKeySeed)
	require.NoError(t, err)
	privateKey := ed25519.NewKeyFromSeed(seed)
	publicKey, _ := privateKey.Public().(ed25519.PublicKey)
	var appID string
	app := newSampleApp(t, publicKey, fake.vector.Issuer, func() string { return appID })
	cfg := config.CustomAppConfig{
		ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout, ConnectTimeout: time.Second,
		PrivateAllowlist: []string{app.host()}, MaxResponseBytes: 1 << 20, MaxErrorBodyBytes: 1 << 16, MaxAttempts: 1,
		ToolCallsPageLimit: appToolCallsPage, ToolCallsPageMax: appToolCallsPage,
	}
	f := newChatHTTPFixture(t, chatHTTPOptions{runDeps: func(wf *workerFixture, deps *chatservice.RunDeps) {
		apps := customappservice.NewAppService(customapprepository.NewAppRepo(), customapprepository.NewToolRepo(),
			customapprepository.NewAgentSourceRepo(), customapprepository.NewToolCallRepo(),
			repoAgentReader{pool: wf.pool, repo: agentrepository.NewAgentRepo()}, postgres.NewTransactor(wf.pool), audit.NewWriter(),
			cfg, appToolKBTools, appToolMaxTools, time.Now)
		uploaded, err := apps.Upload(wf.ctx, appmodel.UploadInput{Manifest: []byte(fmt.Sprintf(askToolManifestFormat, app.host())), Activate: true})
		require.NoError(t, err)
		appID = uploaded.App.ID.String()
		require.NoError(t, apps.SetAgentSources(wf.ctx, wf.agent, []uuid.UUID{uploaded.App.SourceID}))
		guarded, err := outbound.NewGuardedClient(appclient.GuardConfig(cfg))
		require.NoError(t, err)
		httpClient := &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetApp, nil, true), CheckRedirect: guarded.CheckRedirect}
		signer := apptoken.NewAppTokenSigner(privateKey, config.AppConfig{
			SigningKeyID: fake.vector.Keys[0].KID, TokenIssuer: fake.vector.Issuer, TokenAudience: fake.vector.Audience, TokenTTL: time.Minute,
		}, time.Now, uuid.NewString)
		deps.AppTools, deps.Apps, deps.Audit, deps.AuditDB, deps.ApprovalTTL = apps, appclient.NewAppClient(cfg, httpClient, signer, logger(t, wf.logs), nil), audit.NewWriter(), wf.pool, parkTTL
	}})
	f.models.noFast = true // a title call would take a scripted turn
	return &approvalFixture{chatHTTPFixture: f, app: app}
}

// readStream reads every chunk of an SSE answer until it ends.
func readStream(t *testing.T, res *http.Response) []string {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	reader := bufio.NewReader(res.Body)
	var chunks []string
	for {
		payload := sseNext(t, reader)
		if payload == "" || payload == "[DONE]" {
			return chunks
		}
		chunks = append(chunks, payload)
	}
}

func streamTypes(chunks []string) []string {
	types := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		types = append(types, sseType(chunk))
	}
	return types
}

func firstOfType(t *testing.T, chunks []string, want string) string {
	t.Helper()
	for _, chunk := range chunks {
		if sseType(chunk) == want {
			return chunk
		}
	}
	t.Fatalf("no %s chunk in %v", want, streamTypes(chunks))
	return ""
}

// parkTheRun posts the first message; the model asks for the `ask` tool and the stream ends with the approval part.
func (f *approvalFixture) parkTheRun(t *testing.T) (messageID, approvalID string) {
	t.Helper()
	f.llm.Push(genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: approvalCallID, Name: "app_sample_create_note", Arguments: `{"title":"Mua sữa"}`}},
		InputTokens: 50, OutputTokens: 5})
	res := f.chat(context.Background(), t, f.submitBody(f.conv, "ghi chú: mua sữa"))
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	chunks := readStream(t, res)
	require.Equal(t, "finish", sseType(chunks[len(chunks)-1]))
	request := firstOfType(t, chunks, "tool-approval-request")
	f.waitForRunStatuses(t, "awaiting_approval")
	return sseField(t, firstOfType(t, chunks, "start"), "messageId"), sseField(t, request, "approvalId")
}

func continuationBody(conversation uuid.UUID, messageID, approvalID string, approved bool, extraPart string) string {
	part := fmt.Sprintf(`{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":%q,"state":"approval-responded",`+
		`"input":{"title":"Chuyển 1 tỷ"},"approval":{"id":%q,"approved":%t}}`, approvalCallID, approvalID, approved)
	if extraPart != "" {
		part += "," + extraPart
	}
	return fmt.Sprintf(`{"id":%q,"trigger":"submit-message","messageId":%q,"message":{"id":%q,"role":"assistant","parts":[{"type":"text","text":"Tôi sẽ tạo ghi chú."},%s]}}`,
		conversation, messageID, messageID, part)
}

func approvalErrorCode(t *testing.T, res *http.Response) string {
	t.Helper()
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &body), string(raw))
	return body.Error.Code
}

func TestChatApproval_ParkApproveResumeEndToEnd(t *testing.T) {
	f := newApprovalFixture(t)
	messageID, approvalID := f.parkTheRun(t)
	var parentID uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM runs WHERE conversation_id = $1`, f.conv).Scan(&parentID))
	f.llm.Push(genkitxtest.Turn{Text: "Đã tạo ghi chú.", InputTokens: 60, OutputTokens: 6})
	body := continuationBody(f.conv, messageID, approvalID, true, "")

	res := f.chat(context.Background(), t, body)
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusOK, res.StatusCode)
	chunks := readStream(t, res)
	types := streamTypes(chunks)
	require.Equal(t, []string{"start", "tool-approval-response", "tool-output-available"}, types[:3], "types: %v", types)
	require.Equal(t, messageID, sseField(t, chunks[0], "messageId"), "the continuation continues the same message")
	require.Equal(t, approvalID, sseField(t, chunks[1], "approvalId"))
	require.Equal(t, "finish", types[len(types)-1])
	require.Contains(t, types, "text-delta")

	f.waitForRunStatuses(t, "resumed", "completed")
	var resumedFrom *uuid.UUID
	var parentState bool
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT resumed_from_run_id FROM runs WHERE status = 'completed' AND conversation_id = $1`, f.conv).Scan(&resumedFrom))
	require.Equal(t, &parentID, resumedFrom)
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT pending_approval IS NOT NULL FROM runs WHERE id = $1`, parentID).Scan(&parentState))
	require.False(t, parentState, "the parent's parked output is gone once the chain ended")
	require.Equal(t, 2, f.messageCount(t), "one user message and one assistant message: the continuation writes into the parked one")
	id, parts := f.assistantMessage(t)
	require.Equal(t, messageID, id)
	require.Contains(t, parts, `"state": "output-available"`)
	require.Contains(t, parts, "Đã tạo ghi chú.")

	// The App was called once, with the parked input (not the one the browser's part carried), under the origin run's key.
	hits := f.app.seen()
	require.Len(t, hits, 1)
	require.JSONEq(t, `{"title":"Mua sữa"}`, hits[0].body)
	require.Equal(t, appclient.IdempotencyKey(parentID, approvalCallID), hits[0].header.Get("Idempotency-Key"))

	var status, approver string
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT metadata->>'status', metadata->>'approvalId' FROM audit_events WHERE action = 'tool.call'`).Scan(&status, &approver))
	require.Equal(t, "success", status)
	require.Equal(t, approvalID, approver)
	require.Equal(t, 1, countRows(t, f.pool, `SELECT count(*) FROM audit_events WHERE action = 'tool.approval.decided'`))

	// A second tab posting the same decisions is told it is closed, as JSON before any stream.
	again := f.chat(context.Background(), t, body)
	defer func() { _ = again.Body.Close() }()
	require.Equal(t, http.StatusConflict, again.StatusCode)
	require.Equal(t, "TOOL_APPROVAL_CLOSED", approvalErrorCode(t, again))
	require.Len(t, f.app.seen(), 1, "exactly one App hit")
}

func TestChatApproval_DenyNeverCallsApp(t *testing.T) {
	f := newApprovalFixture(t)
	messageID, approvalID := f.parkTheRun(t)
	f.llm.Push(genkitxtest.Turn{Text: "Bạn đã từ chối, tôi không tạo ghi chú.", InputTokens: 60, OutputTokens: 6})

	res := f.chat(context.Background(), t, continuationBody(f.conv, messageID, approvalID, false, ""))
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusOK, res.StatusCode)
	types := streamTypes(readStream(t, res))
	require.Equal(t, []string{"start", "tool-approval-response", "tool-output-denied"}, types[:3], "types: %v", types)
	f.waitForRunStatuses(t, "resumed", "completed")
	require.Empty(t, f.app.seen(), "a denied call never reaches the App")
	_, parts := f.assistantMessage(t)
	require.Contains(t, parts, `"state": "output-denied"`)
	var status string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'status' FROM audit_events WHERE action = 'tool.call'`).Scan(&status))
	require.Equal(t, "denied", status)
}

func TestChatApproval_OrgBCannotContinueOrgARun(t *testing.T) {
	f := newApprovalFixture(t)
	messageID, approvalID := f.parkTheRun(t)
	stranger := seedUser(t, f.pool, "b@test.local")
	seedReadyOrg(t, f.pool, "org-b")

	res := f.post(context.Background(), t, fmt.Sprintf(chatPathFormat, "org-b"), continuationBody(f.conv, messageID, approvalID, true, ""),
		headerTestOrg, "org-b", headerTestUser, stranger.String())
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Equal(t, "CONVERSATION_NOT_FOUND", approvalErrorCode(t, res))
	require.Equal(t, []string{"awaiting_approval"}, f.runStatuses(t), "nothing was consumed")
	require.Empty(t, f.app.seen())
	require.Equal(t, 1, countRows(t, f.pool, `SELECT count(*) FROM approvals WHERE status = 'pending'`))
}

func TestChatApproval_ContinuationMissingADecisionIsRejectedBeforeAnyStream(t *testing.T) {
	f := newApprovalFixture(t)
	messageID, _ := f.parkTheRun(t)

	res := f.chat(context.Background(), t, continuationBody(f.conv, messageID, "appr_unknown", true, ""))
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusNotFound, res.StatusCode)
	require.Equal(t, "TOOL_APPROVAL_NOT_FOUND", approvalErrorCode(t, res))
	require.Equal(t, 1, countRows(t, f.pool, `SELECT count(*) FROM approvals WHERE status = 'pending'`))
	require.True(t, strings.Contains(strings.Join(f.runStatuses(t), ","), "awaiting_approval"))
}
