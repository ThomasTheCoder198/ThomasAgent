package integration

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	appclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/client"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	appToolManifestFormat = `schemaVersion: 1
id: sample
name: Sample App
version: 1.0.0
service:
  baseUrl: http://%s
tools:
  - name: echo_time
    description: Returns the current UTC time and echoes a short note.
    route: /tools/echo_time
    readOnly: true
    timeoutMs: 5000
    inputSchema:
      type: object
      additionalProperties: false
      properties:
        note: { type: string, maxLength: 200 }
`
	appToolAnswer    = `{"time":"00:00","_thomas":{"modelOutput":"It is midnight UTC."}}`
	appToolMaxTools  = 40
	appToolKBTools   = 4
	appToolCallsPage = 10
	// sampleAppManifestPath is the reference App's own manifest (3a.6-1), the one the acceptance run uploads.
	sampleAppManifestPath = "../../../examples/sample-app/manifest.yaml"
	widgetToolsetKBTools  = 4
)

// sampleApp is an httptest Custom App on 127.0.0.1 that verifies the App token like a real App would: signature with
// the core's public key, the audience it was given (its core id), and the request id echoed in rid.
type sampleApp struct {
	server *httptest.Server
	key    ed25519.PublicKey
	mu     sync.Mutex
	hits   []sampleHit
}

type sampleHit struct {
	path   string
	header http.Header
	claims jwt.MapClaims
	body   string
}

func newSampleApp(t *testing.T, key ed25519.PublicKey, issuer string, audience func() string) *sampleApp {
	t.Helper()
	app := &sampleApp{key: key}
	app.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		claims := jwt.MapClaims{}
		parsed, err := jwt.ParseWithClaims(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), claims,
			func(*jwt.Token) (any, error) { return app.key, nil },
			jwt.WithValidMethods([]string{"EdDSA"}), jwt.WithIssuer(issuer), jwt.WithAudience(audience()))
		if err != nil || !parsed.Valid || claims["rid"] != r.Header.Get("X-Request-Id") {
			http.Error(w, `{"error":{"code":"UNAUTHORIZED"}}`, http.StatusUnauthorized)
			return
		}
		app.mu.Lock()
		app.hits = append(app.hits, sampleHit{path: r.URL.Path, header: r.Header.Clone(), claims: claims, body: string(body)})
		app.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, appToolAnswer)
	}))
	t.Cleanup(app.server.Close)
	return app
}

func (a *sampleApp) host() string {
	return strings.TrimPrefix(a.server.URL, "http://")
}

func (a *sampleApp) seen() []sampleHit {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]sampleHit(nil), a.hits...)
}

// TestChatAppTool_RunCallsAppAndAudits runs the real run loop in the real worker against a real Custom App: the App is
// uploaded through AppService and enabled for the Agent, the model asks for its `auto` tool, AppClient signs and sends
// the call, and the run stores the tool part and one tool.call audit row in the org's tenant (R20, R21).
func TestChatAppTool_RunCallsAppAndAudits(t *testing.T) {
	f := newWorkerFixture(t, nil)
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
	apps := customappservice.NewAppService(customapprepository.NewAppRepo(), customapprepository.NewToolRepo(),
		customapprepository.NewAgentSourceRepo(), customapprepository.NewToolCallRepo(),
		repoAgentReader{pool: f.pool, repo: agentrepository.NewAgentRepo()}, postgres.NewTransactor(f.pool), audit.NewWriter(),
		cfg, func() int { return appToolKBTools }, appToolMaxTools, time.Now)

	// Org, Agent, an uploaded App (readOnly, so its default policy is auto) and its enabled source.
	uploaded, err := apps.Upload(f.ctx, appmodel.UploadInput{Manifest: []byte(fmt.Sprintf(appToolManifestFormat, app.host())), Activate: true})
	require.NoError(t, err)
	appID = uploaded.App.ID.String()
	require.Equal(t, appmodel.PolicyAuto, uploaded.App.Tools[0].Policy)
	require.NoError(t, apps.SetAgentSources(f.ctx, f.agent, []uuid.UUID{uploaded.App.SourceID}))

	guarded, err := outbound.NewGuardedClient(appclient.GuardConfig(cfg))
	require.NoError(t, err)
	httpClient := &http.Client{Transport: outbound.Instrument(guarded.Transport, outbound.TargetApp, nil, true), CheckRedirect: guarded.CheckRedirect}
	signer := apptoken.NewAppTokenSigner(privateKey, config.AppConfig{
		SigningKeyID: fake.vector.Keys[0].KID, TokenIssuer: fake.vector.Issuer, TokenAudience: fake.vector.Audience, TokenTTL: time.Minute,
	}, time.Now, uuid.NewString)
	appCaller := appclient.NewAppClient(cfg, httpClient, signer, logger(t, f.logs), nil)

	provider := genkitxtest.NewOpenAIServer(t,
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_1", Name: "app_sample_echo_time", Arguments: `{"note":"hi"}`}}, InputTokens: 50, OutputTokens: 5},
		genkitxtest.Turn{Text: "Bây giờ là nửa đêm.", InputTokens: 120, OutputTokens: 12},
	)
	model := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: provider.URL + "/api/v1", APIKey: "sk-test", KeyVersion: "v1",
		ModelRef: "test/chat", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools},
		ProviderTenantID: tenant.PlatformID,
	}
	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	run := newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, fake.caller(t, f.logs), callLog, func(deps *chatservice.RunDeps) {
		deps.AppTools, deps.Apps, deps.Audit, deps.AuditDB = apps, appCaller, audit.NewWriter(), f.pool
	})
	f.handler.Executor = run

	ctx, requestID := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-1", "Mấy giờ rồi?", "a-1"))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))

	var status string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM runs WHERE id = $1`, started.ID).Scan(&status))
	require.Equal(t, "completed", status)

	// The App saw one signed call: the run's request id, the App's audience, the org, the Agent and the app channel.
	hits := app.seen()
	require.Len(t, hits, 1)
	require.Equal(t, "/tools/echo_time", hits[0].path)
	require.JSONEq(t, `{"note":"hi"}`, hits[0].body)
	require.Equal(t, requestID, hits[0].header.Get("X-Request-Id"))
	require.Equal(t, appclient.IdempotencyKey(started.ID, "call_1"), hits[0].header.Get("Idempotency-Key"))
	require.Equal(t, appID, hits[0].claims["aud"])
	require.Equal(t, testOrgID, hits[0].claims["oid"])
	require.Equal(t, "tool:echo_time", hits[0].claims["scp"])
	require.Equal(t, "app", hits[0].claims["ch"])
	require.Equal(t, f.agent.String(), hits[0].claims["aid"])
	require.NotContains(t, hits[0].claims, "kb", "a Custom App never gets the KB claim (R10)")

	// One tool.call audit row, in the org's tenant, metadata only.
	var tenantID, actor, target, meta string
	require.NoError(t, f.pool.QueryRow(context.Background(),
		`SELECT tenant_id, actor, target_id, metadata::text FROM audit_events WHERE action = 'tool.call'`).Scan(&tenantID, &actor, &target, &meta))
	require.Equal(t, testOrgID, tenantID)
	require.Equal(t, "agent:"+f.agent.String(), actor)
	require.Equal(t, "app_sample_echo_time", target)
	for _, want := range []string{`"status": "success"`, `"source": "app"`, `"appVersion": "1.0.0"`, `"channel": "app"`, `"tool": "echo_time"`, `"toolCallId": "call_1"`} {
		require.Contains(t, meta, want)
	}
	require.NotContains(t, meta, "hi", "the audit row never holds the input")
	require.NotContains(t, meta, "midnight", "nor the output")
	var inputHash string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT metadata->>'inputSha256' FROM audit_events WHERE action = 'tool.call'`).Scan(&inputHash))
	want, err := chatservice.InputSHA256(map[string]any{"note": "hi"})
	require.NoError(t, err)
	require.Equal(t, want, inputHash)

	// The stored assistant message has the tool part with its UI output, and the model read the wrapped model output.
	var parts string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT parts::text FROM messages WHERE id = 'a-1' AND role = 'assistant'`).Scan(&parts))
	require.Contains(t, parts, "dynamic-tool")
	require.Contains(t, parts, "output-available")
	require.Contains(t, parts, `"time": "00:00"`)
	require.NotContains(t, parts, "_thomas", "the UI part never carries the core-only hint")
	require.GreaterOrEqual(t, len(provider.Requests()), 2)
	second := toolResponseOf(t, provider.Requests()[1].Body, "call_1")
	require.Contains(t, second, `<tool_output name="app_sample_echo_time">`)
	require.Contains(t, second, "It is midnight UTC.")

	// The Tools page reads the same row (R20 feeds ListToolCalls).
	page, err := apps.ListToolCalls(f.ctx, appmodel.ToolCallQuery{Params: pagination.Params{Limit: 10}})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "success", page.Items[0].Status)
	require.Equal(t, "app", page.Items[0].Source)

}

// toolResponseOf is what the model read as the response to one tool call: the tool message's content is a JSON string.
func toolResponseOf(t *testing.T, body map[string]any, callID string) string {
	t.Helper()
	for _, m := range body["messages"].([]any) {
		message := m.(map[string]any)
		if message["role"] != "tool" || message["tool_call_id"] != callID {
			continue
		}
		var text string
		raw, _ := message["content"].(string)
		require.NoError(t, json.Unmarshal([]byte(raw), &text))
		return text
	}
	t.Fatalf("no tool response for %s", callID)
	return ""
}

// TestToolsetForWidgetChannel is acceptance criterion 2 (index Acceptance 2): there is no widget UI before M7, so the
// evidence is the toolset the widget channel would get. The real sample manifest is uploaded into a real database, enabled
// for an Agent, and the toolset is built through the same two calls a run makes (AppService.OfferedTools, then
// BuildToolset). create_note (policy ask, not public) must never appear; echo_time (readOnly, public in the manifest)
// appears only after the operator sets public=true.
func TestToolsetForWidgetChannel(t *testing.T) {
	f := newCustomAppFixture(t)
	raw, err := os.ReadFile(filepath.FromSlash(sampleAppManifestPath))
	require.NoError(t, err)
	app := f.upload(t, "org-a", string(raw))
	agent := uuid.MustParse(f.seedAgent(t, "org-a"))
	require.Equal(t, http.StatusOK, f.put(t, "org-a", sourcesPath(agent.String()), map[string]any{"sourceIds": []string{app.SourceID}}).Code)
	ctx := orgContext(f.orgs["org-a"])
	kb, err := chatservice.KBToolDefs()
	require.NoError(t, err)

	toolset := func(channel chatmodel.Channel) []string {
		t.Helper()
		offered, err := f.service.OfferedTools(ctx, agent)
		require.NoError(t, err)
		set, _, err := chatservice.BuildToolset(kb, offered, nil, channel, appToolMaxTools)
		require.NoError(t, err)
		names := make([]string, 0, len(set.Tools))
		for _, tool := range set.Tools {
			names = append(names, tool.ModelName)
		}
		return names
	}

	// The app channel offers both App tools: the owner's own chat is not filtered by public.
	require.Subset(t, toolset(chatmodel.ChannelApp), []string{"app_sample_echo_time", "app_sample_create_note"})

	// Widget, default state: the operator switch is off for both, so neither App tool is offered; the KB tools are.
	widget := toolset(chatmodel.ChannelWidget)
	require.Len(t, widget, widgetToolsetKBTools, "only the KB tools: %v", widget)
	require.NotContains(t, widget, "app_sample_echo_time", "public in the manifest is only the ceiling; the operator switch is off")
	require.NotContains(t, widget, "app_sample_create_note")

	// The manifest never made create_note public, so the operator cannot either, and its policy ask keeps it out.
	_, err = f.service.UpdateTool(ctx, uuid.MustParse(app.toolID("create_note")), appmodel.ToolUpdate{Public: ptr(true)})
	var refused *errors.AppError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, errors.CodeValidationFailed, refused.Code)
	require.Equal(t, errors.FieldCodeNotPublicInManifest, refused.Details["fields"].([]map[string]string)[0]["code"])
	require.NotContains(t, toolset(chatmodel.ChannelWidget), "app_sample_create_note")

	// echo_time becomes available to the widget only after UpdateTool(public=true).
	view, err := f.service.UpdateTool(ctx, uuid.MustParse(app.toolID("echo_time")), appmodel.ToolUpdate{Public: ptr(true)})
	require.NoError(t, err)
	require.True(t, view.Public)
	widget = toolset(chatmodel.ChannelWidget)
	require.Contains(t, widget, "app_sample_echo_time")
	require.NotContains(t, widget, "app_sample_create_note", "create_note stays out of the widget toolset")
	require.Len(t, widget, widgetToolsetKBTools+1)

	// Policy ask removes even a public tool from the widget (a widget visitor cannot approve).
	ask := appmodel.PolicyAsk
	_, err = f.service.UpdateTool(ctx, uuid.MustParse(app.toolID("echo_time")), appmodel.ToolUpdate{Policy: &ask})
	require.NoError(t, err)
	require.NotContains(t, toolset(chatmodel.ChannelWidget), "app_sample_echo_time")
}

func ptr[T any](v T) *T { return &v }
