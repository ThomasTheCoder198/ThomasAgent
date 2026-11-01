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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	approvalrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/repository"
	approvalservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/service"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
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
			cfg, func() int { return appToolKBTools }, appToolMaxTools, time.Now)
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

// parkedRunID is the one parked run of the fixture's conversation.
func (f *approvalFixture) parkedRunID(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM runs WHERE conversation_id = $1 AND status = 'awaiting_approval'`, f.conv).Scan(&id))
	return id
}

// messageParts is the stored parts of one message of a conversation (message ids repeat across conversations).
func messageParts(t *testing.T, pool *pgxpool.Pool, conversationID uuid.UUID, messageID string) string {
	t.Helper()
	var parts string
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE conversation_id = $1 AND id = $2`, conversationID, messageID).Scan(&parts))
	return parts
}

// toolPartOf is the stored tool part of one call, decoded.
func toolPartOf(t *testing.T, parts, callID string) map[string]any {
	t.Helper()
	var list []map[string]any
	require.NoError(t, json.Unmarshal([]byte(parts), &list))
	for _, part := range list {
		if part["toolCallId"] == callID {
			return part
		}
	}
	t.Fatalf("no tool part for %s in %s", callID, parts)
	return nil
}

// approvalAudit is the one audit row of an approval's call: its tenant, status, error code and the run it names.
func approvalAudit(t *testing.T, pool *pgxpool.Pool, approvalID string) (tenantID, status, errorCode, runID string) {
	t.Helper()
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT tenant_id, metadata->>'status', COALESCE(metadata->>'errorCode', ''), metadata->>'runId'
		FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`, approvalID).Scan(&tenantID, &status, &errorCode, &runID))
	return tenantID, status, errorCode, runID
}

// requireClosedApprovalAuditNamesTheApp checks the row of a call whose approval closed without the call running (Stop,
// supersede, expiry) carries what the run's own rows carry (R20): the App, its version, the channel and the manifest
// tool name. Without the App id the Tools page's "Recent calls" (filtered by appId) never shows the row.
func requireClosedApprovalAuditNamesTheApp(t *testing.T, pool *pgxpool.Pool, approvalID string) {
	t.Helper()
	var appID, wantAppID, version, channel, tool string
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT COALESCE(metadata->>'appId', ''), COALESCE(metadata->>'appVersion', ''),
		COALESCE(metadata->>'channel', ''), metadata->>'tool' FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`,
		approvalID).Scan(&appID, &version, &channel, &tool))
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT id::text FROM apps WHERE slug = 'sample'`).Scan(&wantAppID))
	require.Equal(t, wantAppID, appID)
	require.Equal(t, "1.0.0", version)
	require.Equal(t, "app", channel)
	require.Equal(t, "create_note", tool, "the manifest name, like the success rows, not the model-visible app_sample_create_note")
}

func approvalStatus(t *testing.T, pool *pgxpool.Pool, approvalID string) string {
	t.Helper()
	var status string
	require.NoError(t, pool.QueryRow(context.Background(), `SELECT status FROM approvals WHERE id = $1`, approvalID).Scan(&status))
	return status
}

// Stop on a parked run writes to the database directly: nobody listens to it, so nothing is published (R5).
func TestChatApproval_StopClosesAParkedRun(t *testing.T) {
	f := newApprovalFixture(t)
	messageID, approvalID := f.parkTheRun(t)
	runID := f.parkedRunID(t)

	res := f.stop(t, runID.String())
	defer func() { _ = res.Body.Close() }()
	body := readBody(t, res)

	require.Equal(t, http.StatusAccepted, res.StatusCode)
	require.Contains(t, body, `"status":"cancelled"`)
	require.Equal(t, []string{"cancelled"}, f.runStatuses(t))
	require.Equal(t, "cancelled", approvalStatus(t, f.pool, approvalID))
	var errorCode string
	var pendingSet bool
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT error_code, pending_approval IS NOT NULL FROM runs WHERE id = $1`, runID).Scan(&errorCode, &pendingSet))
	require.Empty(t, errorCode, "a Stop is not an error")
	require.False(t, pendingSet, "the parked output is dropped with the run")
	part := toolPartOf(t, messageParts(t, f.pool, f.conv, messageID), approvalCallID)
	require.Equal(t, "output-denied", part["state"])
	require.Equal(t, map[string]any{"id": approvalID, "approved": false, "reason": "stopped"}, part["approval"])
	tenantID, status, _, auditedRun := approvalAudit(t, f.pool, approvalID)
	require.Equal(t, testOrgID, tenantID)
	require.Equal(t, "cancelled", status)
	require.Equal(t, runID.String(), auditedRun)
	require.Empty(t, f.app.seen(), "the call never ran")
	requireClosedApprovalAuditNamesTheApp(t, f.pool, approvalID)

	// A second Stop changes nothing, and a late decision is told the approval is closed.
	again := f.stop(t, runID.String())
	defer func() { _ = again.Body.Close() }()
	againBody := readBody(t, again)
	require.Equal(t, http.StatusAccepted, again.StatusCode)
	require.Contains(t, againBody, `"status":"cancelled"`)
	late := f.chat(context.Background(), t, continuationBody(f.conv, messageID, approvalID, true, ""))
	defer func() { _ = late.Body.Close() }()
	require.Equal(t, http.StatusConflict, late.StatusCode)
	require.Equal(t, "TOOL_APPROVAL_CLOSED", approvalErrorCode(t, late))
	require.Empty(t, f.app.seen())
}

// Plan 3a.3 Review Focus 2: a reload while parked, then a new message. The parked run is cancelled, its approval
// superseded, its stored parts denied, and the history the model reads shows a denied call, not a dangling request.
func TestChatApproval_NewMessageSupersedesAndTheModelSeesADeniedCall(t *testing.T) {
	f := newApprovalFixture(t)
	parkedMessage, approvalID := f.parkTheRun(t)
	parkedRun := f.parkedRunID(t)
	f.llm.Push(genkitxtest.Turn{Text: "Được, tôi bỏ qua ghi chú.", InputTokens: 60, OutputTokens: 6})

	res := f.chat(context.Background(), t, f.submitBody(f.conv, "Thôi, không cần nữa."))
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	chunks := readStream(t, res)
	require.Equal(t, "finish", sseType(chunks[len(chunks)-1]))

	f.waitForRunStatuses(t, "cancelled", "completed")
	require.Equal(t, "superseded", approvalStatus(t, f.pool, approvalID))
	var cancelledID uuid.UUID
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT id FROM runs WHERE status = 'cancelled' AND conversation_id = $1`, f.conv).Scan(&cancelledID))
	require.Equal(t, parkedRun, cancelledID)
	part := toolPartOf(t, messageParts(t, f.pool, f.conv, parkedMessage), approvalCallID)
	require.Equal(t, "output-denied", part["state"])
	require.Equal(t, map[string]any{"id": approvalID, "approved": false, "reason": "superseded"}, part["approval"])
	_, status, _, _ := approvalAudit(t, f.pool, approvalID)
	require.Equal(t, "superseded", status)
	requireClosedApprovalAuditNamesTheApp(t, f.pool, approvalID)
	require.Empty(t, f.app.seen())

	// The new run's model request: the call is paired with a denied response, and nothing dangles.
	requests := f.llm.Requests()
	last := requests[len(requests)-1].Body["messages"].([]any)
	var calls, denials int
	for _, m := range last {
		message := m.(map[string]any)
		calledTools, _ := message["tool_calls"].([]any)
		for _, c := range calledTools {
			if c.(map[string]any)["id"] == approvalCallID {
				calls++
			}
		}
		if message["role"] == "tool" && message["tool_call_id"] == approvalCallID && strings.Contains(fmt.Sprint(message["content"]), "TOOL_APPROVAL_DENIED") {
			denials++
		}
	}
	require.Equal(t, 1, calls)
	require.Equal(t, 1, denials)
}

// Regenerate of the parked message: the parts are closed while the row exists, then the regenerate replaces it. A
// close placed after the delete would change 0 rows, which is an error that rolls the whole begin back, so this pins
// the order against real SQL (M1).
func TestChatApproval_RegenerateParkedMessageClosesPartsFirst(t *testing.T) {
	f := parkWith(t, "call_1")
	var closedAt int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'tool.call'`).Scan(&closedAt))
	require.Zero(t, closedAt)

	run, _, err := f.store.BeginRun(f.ctx, regenerateInput(f.conv, f.agent, f.parked.AssistantMessageID, f.parked.AssistantMessageID))

	require.NoError(t, err)
	require.Equal(t, f.parked.AssistantMessageID, run.AssistantMessageID, "the regenerate keeps the id for the new answer (R6)")
	require.Equal(t, map[string]string{"appr_call_1": "superseded"}, f.approvalStatuses(t))
	_, status, _, auditedRun := approvalAudit(t, f.pool, "appr_call_1")
	require.Equal(t, "superseded", status)
	require.Equal(t, f.parked.ID.String(), auditedRun)
	parkedStatus, pendingSet := f.parentRow(t)
	require.Equal(t, "cancelled", parkedStatus)
	require.False(t, pendingSet)
	require.Zero(t, f.count(t, `SELECT count(*) FROM messages WHERE conversation_id = $1 AND id = $2`, f.conv, f.parked.AssistantMessageID),
		"the old assistant row is gone: the regenerate replaces it")
}

func TestChatApproval_NewSubmitSupersedesAndClosesTheStoredParts(t *testing.T) {
	f := parkWith(t, "call_1", "call_2")

	run, _, err := f.store.BeginRun(f.ctx, submitInput(f.conv, f.agent, "u-2", "Thôi, không cần nữa.", "a-2"))

	require.NoError(t, err)
	require.NotEqual(t, f.parked.ID, run.ID)
	require.Equal(t, map[string]string{"appr_call_1": "superseded", "appr_call_2": "superseded"}, f.approvalStatuses(t))
	parts := f.storedParts(t)
	require.NotContains(t, parts, "approval-requested")
	require.JSONEq(t, `{"id":"appr_call_1","approved":false,"reason":"superseded"}`, partAt(t, parts, 1, "approval"))
	require.JSONEq(t, `{"id":"appr_call_2","approved":false,"reason":"superseded"}`, partAt(t, parts, 2, "approval"))
	require.Equal(t, 2, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.call' AND metadata->>'status' = 'superseded'`),
		"one audit row per closed approval")
	status, pendingSet := f.parentRow(t)
	require.Equal(t, "cancelled", status)
	require.False(t, pendingSet)
}

// A begin that fails after the supersede (a regenerate of a message that is not the last) rolls the whole transaction
// back: the parked run, its approval and its parts are exactly as they were.
func TestChatApproval_ABeginThatFailsLeavesTheParkedRunAlone(t *testing.T) {
	f := parkWith(t, "call_1")
	before := f.storedParts(t)

	_, _, err := f.store.BeginRun(f.ctx, regenerateInput(f.conv, f.agent, "not-the-last-message", "a-2"))

	require.ErrorIs(t, err, errors.ErrNotFound)
	require.Equal(t, map[string]string{"appr_call_1": "pending"}, f.approvalStatuses(t))
	status, pendingSet := f.parentRow(t)
	require.Equal(t, "awaiting_approval", status)
	require.True(t, pendingSet)
	require.Equal(t, before, f.storedParts(t))
	require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.call'`))
}

// A tool-less conversation never touches approvals: BeginRun with no parked run is the ordinary path.
func TestChatApproval_BeginWithNothingParkedChangesNoApproval(t *testing.T) {
	f := newLeaseFixture(t)

	_, _, err := f.store.BeginRun(f.ctx, submitInput(f.conv, f.agent, "u-1", "xin chào", "a-1"))

	require.NoError(t, err)
	require.Zero(t, countRows(t, f.pool, `SELECT count(*) FROM audit_events WHERE action = 'tool.call'`))
}

// Steer targets a running run only: a parked one is not active (409 RUN_NOT_ACTIVE, unchanged ActiveRun).
func TestSteer_ParkedRunIsNotActive(t *testing.T) {
	f := parkWith(t, "call_1")

	_, err := f.store.ActiveRun(f.ctx, f.parked.ID)

	require.ErrorIs(t, err, errors.ErrRunNotActive)
}

// parkedElsewhere parks one run in a new conversation of org, owned by a user of its own, on one approval.
func parkedElsewhere(t *testing.T, base *leaseFixture, org, email, callID string) parkedConversation {
	t.Helper()
	if countRows(t, base.pool, `SELECT count(*) FROM organizations WHERE id = $1`, org) == 0 {
		seedReadyOrg(t, base.pool, org)
	}
	user := seedUser(t, base.pool, email)
	f := &leaseFixture{pool: base.pool, store: base.store, ctx: conversationContext(org, user), conv: uuid.New(), agent: seedAgent(t, base.pool, org, "agent-"+uuid.NewString()), user: user}
	_, _, err := f.store.EnsureConversation(f.ctx, f.conv, f.agent, user)
	require.NoError(t, err)
	run := f.begin(t, "1")
	lease := claim(t, f.store, f.ctx, run)
	parked := run
	parked.Status = convmodel.RunStatusAwaitingApproval
	assistant := convmodel.Message{ID: run.AssistantMessageID, Role: convmodel.RoleAssistant, Parts: json.RawMessage(
		`[{"type":"text","text":"Tôi sẽ tạo ghi chú."},{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"` + callID +
			`","state":"approval-requested","approval":{"id":"appr_` + callID + `"}}]`)}
	require.NoError(t, f.store.ParkRun(f.ctx, lease, parked, assistant, json.RawMessage(parkedState),
		[]approvalmodel.Approval{parkInput(run.ID, run.ConversationID, "appr_"+callID, callID)}))
	return parkedConversation{leaseFixture: f, parked: run}
}

func (f parkedConversation) makeDue(t *testing.T) {
	t.Helper()
	_, err := f.pool.Exec(context.Background(), `UPDATE approvals SET expires_at = now() - interval '1 minute' WHERE run_id = $1`, f.parked.ID)
	require.NoError(t, err)
}

func newApprovalSweep(base *leaseFixture) approvalservice.ApprovalService {
	return approvalservice.NewApprovalService(approvalrepository.NewApprovalRepo(), base.pool, base.store, nil)
}

// R4: the sweep is a platform job (no tenant and no user in its ctx), so each run goes through the ctx ExpireDue builds
// from its candidate row (tenant and conversation owner) and the real user-scoped lock, and each audit row carries its
// own tenant.
func TestApprovalExpiry_SweepClosesAcrossTenants(t *testing.T) {
	a := parkWith(t, "call_1")
	b := parkedElsewhere(t, a.leaseFixture, "org-b", "b@test.local", "call_2")
	notDue := parkedElsewhere(t, a.leaseFixture, "org-b", "c@test.local", "call_3")
	a.makeDue(t)
	b.makeDue(t)

	expired, err := newApprovalSweep(a.leaseFixture).ExpireDue(context.Background())

	require.NoError(t, err)
	require.EqualValues(t, 2, expired)
	for _, c := range []struct {
		fixture    parkedConversation
		approvalID string
		org        string
		hasApp     bool
		tool       string
	}{
		// a is backed by a live App row (parkWith seeds one): the row names it and the manifest tool. b has no tool row
		// behind its approval: the row keeps the model-visible name and no App id.
		{a, "appr_call_1", "org-a", true, "create_note"},
		{b, "appr_call_2", "org-b", false, "app_sample_create_note"},
	} {
		require.Equal(t, "expired", approvalStatus(t, a.pool, c.approvalID))
		var status, code string
		var pendingSet bool
		require.NoError(t, a.pool.QueryRow(context.Background(), `SELECT status, error_code, pending_approval IS NOT NULL FROM runs WHERE id = $1`, c.fixture.parked.ID).Scan(&status, &code, &pendingSet))
		require.Equal(t, "cancelled", status)
		require.Equal(t, "TOOL_APPROVAL_EXPIRED", code)
		require.False(t, pendingSet)
		parts := messageParts(t, a.pool, c.fixture.conv, c.fixture.parked.AssistantMessageID)
		require.JSONEq(t, `"output-denied"`, partAt(t, parts, 1, "state"))
		require.JSONEq(t, `{"id":"`+c.approvalID+`","approved":false,"reason":"expired"}`, partAt(t, parts, 1, "approval"))
		tenantID, auditStatus, errorCode, _ := approvalAudit(t, a.pool, c.approvalID)
		require.Equal(t, c.org, tenantID, "each audit row carries its own tenant")
		require.Equal(t, "expired", auditStatus)
		require.Equal(t, "TOOL_APPROVAL_EXPIRED", errorCode)
		var hasAppID bool
		var channel, tool string
		require.NoError(t, a.pool.QueryRow(context.Background(), `SELECT metadata ? 'appId', metadata->>'channel', metadata->>'tool'
			FROM audit_events WHERE action = 'tool.call' AND metadata->>'approvalId' = $1`, c.approvalID).Scan(&hasAppID, &channel, &tool))
		require.Equal(t, c.hasApp, hasAppID)
		require.Equal(t, "app", channel)
		require.Equal(t, c.tool, tool)
	}
	require.Equal(t, "pending", approvalStatus(t, a.pool, "appr_call_3"), "a not-yet-due approval stays pending")
	status, pendingSet := notDue.parentRow(t)
	require.Equal(t, "awaiting_approval", status)
	require.True(t, pendingSet)

	again, err := newApprovalSweep(a.leaseFixture).ExpireDue(context.Background())
	require.NoError(t, err)
	require.Zero(t, again, "a second tick finds nothing")
}

// C1: a decision committed between the sweep's read and its close is never overwritten. Deterministic: the two steps of
// the sweep are run by hand.
func TestApprovalExpiry_ConsumedBetweenSelectAndCloseIsUntouched(t *testing.T) {
	dueCandidate := func(t *testing.T, f parkedConversation) approvalmodel.ExpiryCandidate {
		t.Helper()
		f.makeDue(t)
		candidates, err := approvalrepository.NewApprovalRepo().ExpiryCandidates(context.Background(), f.pool, 100)
		require.NoError(t, err)
		require.Len(t, candidates, 1)
		require.Equal(t, f.parked.ID, candidates[0].RunID)
		require.Equal(t, f.user, candidates[0].UserID, "the candidate names the conversation owner")
		return candidates[0]
	}
	noExpiredAudit := func(t *testing.T, f parkedConversation) {
		t.Helper()
		require.Zero(t, f.count(t, `SELECT count(*) FROM audit_events WHERE action = 'tool.call' AND metadata->>'status' = 'expired'`))
	}

	t.Run("consumed", func(t *testing.T) {
		f := parkWith(t, "call_1")
		candidate := dueCandidate(t, f)
		before := f.storedParts(t)
		// Exactly what a committed consume leaves.
		_, err := f.pool.Exec(context.Background(), `UPDATE approvals SET status = 'approved', decided_at = now() WHERE run_id = $1`, f.parked.ID)
		require.NoError(t, err)
		_, err = f.pool.Exec(context.Background(), `UPDATE runs SET status = 'resumed' WHERE id = $1`, f.parked.ID)
		require.NoError(t, err)

		expired, err := f.store.ExpireParkedRun(approvalservice.ExpiryContext(context.Background(), candidate), candidate.ConversationID, candidate.RunID)

		require.NoError(t, err)
		require.Zero(t, expired)
		require.Equal(t, "approved", approvalStatus(t, f.pool, "appr_call_1"))
		status, _ := f.parentRow(t)
		require.Equal(t, "resumed", status)
		require.Equal(t, before, f.storedParts(t), "the stored parts are byte-identical")
		noExpiredAudit(t, f)
	})

	t.Run("stopped meanwhile", func(t *testing.T) {
		f := parkWith(t, "call_1")
		candidate := dueCandidate(t, f)
		_, err := f.store.CancelParkedRun(f.ctx, f.parked.ID)
		require.NoError(t, err)
		before := f.storedParts(t)

		expired, err := f.store.ExpireParkedRun(approvalservice.ExpiryContext(context.Background(), candidate), candidate.ConversationID, candidate.RunID)

		require.NoError(t, err)
		require.Zero(t, expired)
		require.Equal(t, "cancelled", approvalStatus(t, f.pool, "appr_call_1"))
		require.Equal(t, before, f.storedParts(t))
		noExpiredAudit(t, f)
	})

	// N1: the conversation lock is user-scoped, so a tenant-only ctx finds no conversation and writes nothing; the ctx
	// ExpireDue builds (tenant and owner) expires it.
	t.Run("the owner is required in ctx", func(t *testing.T) {
		f := parkWith(t, "call_1")
		candidate := dueCandidate(t, f)
		before := f.storedParts(t)

		_, err := f.store.ExpireParkedRun(tenant.WithID(context.Background(), candidate.TenantID), candidate.ConversationID, candidate.RunID)

		require.ErrorIs(t, err, errors.ErrConversationNotFound)
		require.Equal(t, "pending", approvalStatus(t, f.pool, "appr_call_1"))
		require.Equal(t, before, f.storedParts(t))
		noExpiredAudit(t, f)

		expired, err := f.store.ExpireParkedRun(approvalservice.ExpiryContext(context.Background(), candidate), candidate.ConversationID, candidate.RunID)
		require.NoError(t, err)
		require.Equal(t, 1, expired)
		require.Equal(t, "expired", approvalStatus(t, f.pool, "appr_call_1"))
	})
}

// A run that is not due yet is left alone by the close itself, not only by the candidate read.
func TestApprovalExpiry_ARunThatIsNotDueIsLeftAlone(t *testing.T) {
	f := parkWith(t, "call_1")
	before := f.storedParts(t)

	expired, err := f.store.ExpireParkedRun(f.ctx, f.conv, f.parked.ID)

	require.NoError(t, err)
	require.Zero(t, expired)
	require.Equal(t, "pending", approvalStatus(t, f.pool, "appr_call_1"))
	require.Equal(t, before, f.storedParts(t))
	status, pendingSet := f.parentRow(t)
	require.Equal(t, "awaiting_approval", status)
	require.True(t, pendingSet)
}

// A close that finds the message gone changes 0 rows and is an INTERNAL_ERROR that rolls the transaction back: the
// approvals are not left closed with their parts open.
func TestApprovalExpiry_ACloseWithoutItsMessageRollsBack(t *testing.T) {
	f := parkWith(t, "call_1")
	f.makeDue(t)
	_, err := f.pool.Exec(context.Background(), `DELETE FROM messages WHERE conversation_id = $1 AND id = $2`, f.conv, f.parked.AssistantMessageID)
	require.NoError(t, err)

	_, err = f.store.ExpireParkedRun(f.ctx, f.conv, f.parked.ID)

	require.ErrorIs(t, err, errors.ErrInternalError)
	require.Equal(t, "pending", approvalStatus(t, f.pool, "appr_call_1"))
	status, _ := f.parentRow(t)
	require.Equal(t, "awaiting_approval", status)
}
