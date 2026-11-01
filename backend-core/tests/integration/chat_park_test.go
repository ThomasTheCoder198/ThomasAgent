package integration

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/runstream"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	parkTTL = 30 * time.Minute
	// askToolManifestFormat is an App whose only tool changes data (not readOnly), so its default policy is ask (OD-2).
	askToolManifestFormat = `schemaVersion: 1
id: sample
name: Sample App
version: 1.0.0
service:
  baseUrl: http://%s
tools:
  - name: create_note
    description: Saves a note.
    route: /tools/create_note
    timeoutMs: 5000
    inputSchema:
      type: object
      additionalProperties: false
      properties:
        title: { type: string, maxLength: 200 }
`
)

// TestChatPark_WorkerParksAndReleasesLease runs the real run loop in the real worker with a model that asks for an `ask`
// tool: the run parks (M3a R1), holds no lease, stores one pending approval and the approval part, never calls the App,
// and the relay ends the stream with a plain finish.
func TestChatPark_WorkerParksAndReleasesLease(t *testing.T) {
	f := newWorkerFixture(t, nil)
	fake := newFakeRagx(t) // only for its token vector: the key the App would verify tokens with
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
	apps := customappservice.NewAppService(customapprepository.NewAppRepo(), customapprepository.NewToolRepo(),
		customapprepository.NewAgentSourceRepo(), customapprepository.NewToolCallRepo(),
		repoAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}, postgres.NewTransactor(f.pool), audit.NewWriter(),
		cfg, func() int { return appToolKBTools }, appToolMaxTools, time.Now)
	uploaded, err := apps.Upload(f.ctx, appmodel.UploadInput{Manifest: []byte(fmt.Sprintf(askToolManifestFormat, app.host())), Activate: true})
	require.NoError(t, err)
	appID = uploaded.App.ID.String()
	require.Equal(t, appmodel.PolicyAsk, uploaded.App.Tools[0].Policy, "a tool that changes data starts as ask")
	require.NoError(t, apps.SetAgentSources(f.ctx, f.agent, []uuid.UUID{uploaded.App.SourceID}))

	guarded, err := outbound.NewGuardedClient(appclient.GuardConfig(cfg))
	require.NoError(t, err)
	httpClient := &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetApp, nil, true), CheckRedirect: guarded.CheckRedirect}
	signer := apptoken.NewAppTokenSigner(privateKey, config.AppConfig{
		SigningKeyID: fake.vector.Keys[0].KID, TokenIssuer: fake.vector.Issuer, TokenAudience: fake.vector.Audience, TokenTTL: time.Minute,
	}, time.Now, uuid.NewString)
	appCaller := appclient.NewAppClient(cfg, httpClient, signer, logger(t, f.logs), nil)

	provider := genkitxtest.NewOpenAIServer(t,
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "app_sample_create_note", Arguments: `{"title":"Mua sữa"}`}}, InputTokens: 50, OutputTokens: 5},
	)
	model := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: provider.URL + "/api/v1", APIKey: "sk-test", KeyVersion: "v1",
		ModelRef: "test/chat", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools},
		ProviderTenantID: tenant.PlatformID,
	}
	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	run := newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, fake.caller(t, f.logs), callLog, func(deps *chatservice.RunDeps) {
		deps.AppTools, deps.Apps, deps.Audit, deps.AuditDB, deps.ApprovalTTL = apps, appCaller, audit.NewWriter(), f.pool, parkTTL
	})
	f.handler.Executor = run

	ctx, _ := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-1", "ghi chú: mua sữa", "a-1"))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))

	// The run is parked: no lease, the parked state stored, nothing else running.
	var status string
	var leaseHeld, hasState bool
	var errorCode string
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT status, lease_token IS NOT NULL, pending_approval IS NOT NULL, error_code FROM runs WHERE id = $1`, started.ID).Scan(&status, &leaseHeld, &hasState, &errorCode))
	require.Equal(t, "awaiting_approval", status)
	require.False(t, leaseHeld, "a parked run holds no worker slot")
	require.True(t, hasState)
	require.Empty(t, errorCode)

	var state chatmodel.ParkedRun
	var raw []byte
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT pending_approval FROM runs WHERE id = $1`, started.ID).Scan(&raw))
	require.NoError(t, json.Unmarshal(raw, &state))
	require.Equal(t, started.ID, state.OriginRunID)
	require.Len(t, state.PartialResponses, 1)
	require.Nil(t, state.PartialResponses[0])
	require.Equal(t, "call_1", state.Messages[len(state.Messages)-1].Content[0].ToolRequest.Ref)

	// One pending approval, bound to the tool row and the run's input hash; the App was never called.
	var approvalID, callID, toolName, approvalStatus, inputHash string
	var toolRow *uuid.UUID
	var expires time.Time
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT id, tool_call_id, tool_name, status, tool_id, input_sha256, expires_at FROM approvals WHERE run_id = $1`, started.ID).Scan(
		&approvalID, &callID, &toolName, &approvalStatus, &toolRow, &inputHash, &expires))
	require.Regexp(t, `^appr_[0-9a-f]{32}$`, approvalID)
	require.Equal(t, "call_1", callID)
	require.Equal(t, "app_sample_create_note", toolName)
	require.Equal(t, "pending", approvalStatus)
	require.NotNil(t, toolRow)
	require.WithinDuration(t, time.Now().Add(parkTTL), expires, time.Minute)
	want, err := chatservice.InputSHA256(map[string]any{"title": "Mua sữa"})
	require.NoError(t, err)
	require.Equal(t, want, inputHash)
	var approvals int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM approvals WHERE run_id = $1`, started.ID).Scan(&approvals))
	require.Equal(t, 1, approvals)
	require.Empty(t, app.seen(), "an ask tool never runs before approval")
	var audited int
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE action = 'tool.call'`).Scan(&audited))
	require.Zero(t, audited, "R20 audits the call when its approval closes, not while it waits")

	// The stored message carries the approval part, not an error.
	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, `"state": "approval-requested"`)
	require.Contains(t, parts, approvalID)
	require.NotContains(t, parts, "output-error")

	// The relay ends the stream with finish, never an error part: the browser reads the approval part and waits.
	outcome, received, end := f.relay(t, f.redis, started, f.window(started))
	require.Equal(t, runstream.TerminalRelayed, outcome)
	require.Equal(t, chatmodel.Finish{Parked: true}, received[len(received)-1])
	require.Equal(t, chatmodel.Finish{}, end)
	encoder := uistream.NewEncoder()
	var chunks []string
	for _, event := range append(received, end) {
		frames, err := encoder.Encode(event)
		require.NoError(t, err)
		for _, frame := range frames {
			chunks = append(chunks, string(frame))
		}
	}
	joined := fmt.Sprint(chunks)
	require.Contains(t, joined, `"type":"tool-approval-request"`)
	require.Contains(t, joined, `"approvalId":"`+approvalID+`"`)
	require.NotContains(t, joined, `"type":"error"`)
	require.Equal(t, `{"type":"finish"}`, chunks[len(chunks)-1])
}
