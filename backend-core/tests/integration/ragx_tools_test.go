package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

func TestRagxTools_FakeRagxVerifiesTheToolToken(t *testing.T) {
	fake := newFakeRagx(t)
	logs := &bytes.Buffer{}
	caller := fake.caller(t, logs)
	kb := uuid.New()
	fake.setResponder(ragxJSON(http.StatusOK, `{"data":{"results":[],"insufficientEvidence":true},"meta":{"requestId":"x"}}`))
	_, err := caller.CallTool(orgContext("org-a"), kb, ragx.ToolKBSearch, json.RawMessage(`{"query":"x"}`))
	require.NoError(t, err)
	call := fake.calls()[0]
	require.Equal(t, "/v1/tools/kb_search", call.path)
	require.Equal(t, kb.String(), call.claims["kb"])
	require.Equal(t, "tool:kb_search", call.claims["scp"])
	require.Equal(t, "org-a", call.claims["oid"])
	require.Contains(t, logs.String(), `"msg":"tool.call"`)

	fake.setResponder(ragxError(http.StatusNotFound, "KB_NOT_FOUND"))
	_, err = caller.GetKnowledgeBase(orgContext("org-a"), kb)
	require.Equal(t, errors.CodeKbNotFound, errors.CodeOf(err))
}

const ragxManifestFixturePath = "../../internal/chat/service/testdata/ragx-manifest.json"

// ragxManifestAnswer serves ragx's App manifest at /v1/manifest (the 3a.4-1 document, one KB description reworded so a
// test can tell where the model's tool block came from) and the tool answer everywhere else.
func ragxManifestAnswer(t *testing.T, status int) http.HandlerFunc {
	t.Helper()
	raw, err := os.ReadFile(ragxManifestFixturePath)
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(raw, &document))
	document["tools"].([]any)[0].(map[string]any)["description"] = ragxManifestSearchDescription
	body, err := json.Marshal(map[string]any{"data": document, "meta": map[string]any{"requestId": "x"}})
	require.NoError(t, err)
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/manifest" && status == http.StatusOK:
			ragxJSON(http.StatusOK, string(body))(w, r)
		case r.URL.Path == "/v1/manifest":
			ragxError(status, "INTERNAL_ERROR")(w, r)
		default:
			ragxJSON(http.StatusOK, ragxSearchBody)(w, r)
		}
	}
}

const ragxManifestSearchDescription = "kb_search as described by the ragx manifest"

// runOfferingKBTools runs one chat turn whose KB tools come from the fake ragx's manifest and returns what the provider
// was offered as (name, description) in order, plus the fake ragx and the run's logs.
func runOfferingKBTools(t *testing.T, manifestStatus int) (names, descriptions []string, ragxServer *fakeRagx, logs string) {
	t.Helper()
	f := newWorkerFixture(t, nil)
	provider := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "Xin chào.", InputTokens: 10, OutputTokens: 2})
	ragxServer = newFakeRagx(t)
	ragxServer.setResponder(ragxManifestAnswer(t, manifestStatus))
	model := llmmodel.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: llmmodel.KindOpenRouter, BaseURL: provider.URL + "/api/v1", APIKey: "sk-test", KeyVersion: "v1",
		ModelRef: "test/chat", Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools},
		ProviderTenantID: tenant.PlatformID,
	}
	caller := ragxServer.caller(t, f.logs)
	embedded, err := chatservice.KBToolDefs()
	require.NoError(t, err)
	manifest := ragx.NewKBManifest(caller.GetManifest, time.Minute, time.Now, logger(t, f.logs))
	callLog := calllog.New(logger(t, f.logs), nil, config.LLMLogConfig{})
	f.handler.Executor = newRunServiceUnderTest(t, f, repoAgents{pool: f.pool}, chatOnlyModels{model: model}, caller, callLog,
		func(deps *chatservice.RunDeps) { deps.KBTools = chatservice.NewManifestKBSource(embedded, manifest) })

	ctx, _ := withRequestID(f.ctx)
	started, outboxID, err := f.store.BeginRun(ctx, submitInput(f.conv, f.agent, "u-1", "Chào", "a-1"))
	require.NoError(t, err)
	relay := &jobs.OutboxRelay{Pool: f.pool, Redis: f.redis, BatchSize: 10, Log: logger(t, f.logs)}
	require.NoError(t, relay.PublishOne(context.Background(), outboxID))
	require.NoError(t, f.chatRunsConsumer(t).PollOnce(context.Background(), f.handler.Handle))
	var status string
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT status FROM runs WHERE id = $1`, started.ID).Scan(&status))
	require.Equal(t, "completed", status)

	for _, entry := range provider.Requests()[0].Body["tools"].([]any) {
		function := entry.(map[string]any)["function"].(map[string]any)
		names = append(names, function["name"].(string))
		descriptions = append(descriptions, function["description"].(string))
	}
	return names, descriptions, ragxServer, f.logs.buf.String()
}

var kbToolNames = []string{"kb_search", "kb_read_section", "kb_outline", "kb_list_documents"}

func TestRagxTools_ARunOffersTheKBToolsFromTheRagxManifest(t *testing.T) {
	names, descriptions, ragxServer, logs := runOfferingKBTools(t, http.StatusOK)
	require.Equal(t, kbToolNames, names, "core's order and names")
	require.Equal(t, ragxManifestSearchDescription, descriptions[0], "the description is the manifest's")
	var manifestCalls int
	for _, call := range ragxServer.calls() {
		if call.path == "/v1/manifest" {
			manifestCalls++
			require.Equal(t, "kb:read", call.claims["scp"])
			require.Equal(t, testOrgID, call.claims["oid"], "fetched with the run's tenant")
		}
	}
	require.Equal(t, 1, manifestCalls)
	require.NotContains(t, logs, "ragx manifest unavailable")
}

func TestRagxTools_ARunStillOffersTheKBToolsWhenTheManifestRouteFails(t *testing.T) {
	names, descriptions, _, logs := runOfferingKBTools(t, http.StatusServiceUnavailable)
	require.Equal(t, kbToolNames, names)
	require.NotEqual(t, ragxManifestSearchDescription, descriptions[0], "the embedded definition is used")
	require.Equal(t, 1, strings.Count(logs, "ragx manifest unavailable"), "one warning, the run proceeds")
}
