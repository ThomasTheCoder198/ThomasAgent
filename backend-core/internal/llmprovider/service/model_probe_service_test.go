package service_test

import (
	"bytes"
	"context"
	stderrors "errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/calllog"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagemodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/model"
	usageservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/service"
)

type fakeProbeResolver struct{ m model.ResolvedModel }

func (f fakeProbeResolver) ResolveModel(context.Context, uuid.UUID) (model.ResolvedModel, error) {
	return f.m, nil
}

type recordedCalls struct{ calls []calllog.LLMCall }

func (r *recordedCalls) LLM(_ context.Context, call calllog.LLMCall) { r.calls = append(r.calls, call) }

func TestProbe_ChatModelAnswersAndLogsOneCall(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "OK", InputTokens: 4, OutputTokens: 1})
	calls := &recordedCalls{}
	probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
		ProviderKind: model.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "k", ModelRef: "m",
		Capabilities: []model.Capability{model.CapabilityChat},
	}}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}), calls, nil, time.Second, discardLog)

	result, err := probe.Probe(context.Background(), uuid.New())

	require.NoError(t, err)
	require.GreaterOrEqual(t, result.LatencyMS, int64(0))
	require.Len(t, calls.calls, 1)
	require.Equal(t, int64(4), calls.calls[0].InputTokens)
	require.Empty(t, calls.calls[0].ErrorCode)
}

func TestProbe_LogsTheCostAndTokenDetailsTheProviderReported(t *testing.T) {
	cost := 0.000005
	cases := []struct {
		name     string
		turn     genkitxtest.Turn
		wantCost float64
	}{
		{"reported", genkitxtest.Turn{Text: "OK", InputTokens: 4, OutputTokens: 3, CachedTokens: 2, ReasoningTokens: 1, Cost: &cost}, cost},
		{"unreported logs zero", genkitxtest.Turn{Text: "OK", InputTokens: 4, OutputTokens: 3}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := genkitxtest.NewOpenAIServer(t, tc.turn)
			calls := &recordedCalls{}
			probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
				ProviderKind: model.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "k", ModelRef: "m",
				Capabilities: []model.Capability{model.CapabilityChat},
			}}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}), calls, nil, time.Second, discardLog)

			_, err := probe.Probe(context.Background(), uuid.New())

			require.NoError(t, err)
			require.Len(t, calls.calls, 1)
			require.Equal(t, tc.wantCost, calls.calls[0].CostUSD)
			require.Equal(t, int64(tc.turn.CachedTokens), calls.calls[0].CachedTokens)
			require.Equal(t, int64(tc.turn.ReasoningTokens), calls.calls[0].ReasoningTokens)
		})
	}
}

func TestProbe_CompatibleProvidersSendOutputTokenLimit(t *testing.T) {
	for _, kind := range []model.ProviderKind{model.KindOpenAI, model.KindOpenAICompatible, model.KindOllama} {
		t.Run(string(kind), func(t *testing.T) {
			server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "OK"})
			probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
				ProviderKind: kind, BaseURL: server.URL, APIKey: "k", ModelRef: "m",
				Capabilities: []model.Capability{model.CapabilityChat},
			}}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}), &recordedCalls{}, nil, time.Second, discardLog)

			_, err := probe.Probe(context.Background(), uuid.New())

			require.NoError(t, err)
			require.Len(t, server.Requests(), 1)
			require.Equal(t, float64(16), server.Requests()[0].Body["max_tokens"])
		})
	}
}

func TestProbe_RejectedKeyIsProviderRejected(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Status: 401})
	calls := &recordedCalls{}
	probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
		ProviderKind: model.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "bad", ModelRef: "m",
		Capabilities: []model.Capability{model.CapabilityChat},
	}}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}), calls, nil, time.Second, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.ErrorIs(t, err, errors.ErrLLMProviderRejected)
	require.Equal(t, string(errors.CodeLLMProviderRejected), calls.calls[0].ErrorCode)
}

func TestProbe_EmbeddingOnlyModelIsNotTestableInCore(t *testing.T) {
	probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
		ProviderKind: model.KindOpenAI, Capabilities: []model.Capability{model.CapabilityEmbedding},
	}}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}), &recordedCalls{}, nil, time.Second, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.ErrorIs(t, err, errors.ErrLLMModelCapabilityMismatch)
}

func TestProbe_DecisionModelAnswersOverSystemOne(t *testing.T) {
	server := genkitxtest.NewDecisionsServer(t, map[string]any{"greeting": map[string]any{"type": "noul", "noul": 0.97}})
	probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
		ProviderKind: model.KindOpenRouter, BaseURL: server.URL + "/api/v1", APIKey: "k", ModelRef: "typesafe/jev-1.14",
		Capabilities: []model.Capability{model.CapabilityDecision},
	}}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}), &recordedCalls{}, nil, time.Second, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.NoError(t, err)
	require.Equal(t, "/api/alpha/decisions", server.Requests()[0].Path)
}

func countingRegistry(maxRetries int) *genkitx.Registry {
	return genkitx.NewModelRegistry(genkitx.Config{
		CacheSize: 1, MaxRetries: maxRetries,
		HTTPClient: &http.Client{Transport: genkitx.CountAttempts(http.DefaultTransport)},
	})
}

func TestProbe_LogsHowManyAttemptsTheSDKMade(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Status: 503}, genkitxtest.Turn{Status: 503})
	calls := &recordedCalls{}
	probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
		ProviderKind: model.KindOpenAICompatible, BaseURL: server.URL, APIKey: "k", ModelRef: "m",
		Capabilities: []model.Capability{model.CapabilityChat},
	}}, countingRegistry(1), calls, nil, 10*time.Second, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.ErrorIs(t, err, errors.ErrProviderUnavailable)
	require.Len(t, server.Requests(), 2)
	require.Equal(t, 2, calls.calls[0].Attempt, "llm.call reports the retry the SDK made")
	require.Equal(t, string(errors.CodeProviderUnavailable), calls.calls[0].ErrorCode)
}

func TestProbe_ASingleAttemptRegistryMakesOneRequest(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Status: 503}, genkitxtest.Turn{Status: 503})
	calls := &recordedCalls{}
	probe := service.NewModelProbeService(fakeProbeResolver{model.ResolvedModel{
		ProviderKind: model.KindOpenAICompatible, BaseURL: server.URL, APIKey: "k", ModelRef: "m",
		Capabilities: []model.Capability{model.CapabilityChat},
	}}, countingRegistry(0), calls, nil, 10*time.Second, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.ErrorIs(t, err, errors.ErrProviderUnavailable)
	require.Len(t, server.Requests(), 1, "the Test button never multiplies its bound by retries")
	require.Equal(t, 1, calls.calls[0].Attempt)
}

var discardLog = slog.New(slog.NewJSONHandler(io.Discard, nil))

// probeLedger keeps the calls and the context facts the probe's ledger write must satisfy.
type probeLedger struct {
	t   *testing.T
	err error
	mu  sync.Mutex
	// calls, tenants and ctxErrs are one entry per Record: the call, the tenant of its ctx and whether ctx had ended.
	calls   []usageservice.LedgerCall
	tenants []string
	ctxErrs []error
}

func (l *probeLedger) Record(ctx context.Context, call usageservice.LedgerCall) (usagemodel.Entry, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
	tenantID, _ := tenant.ID(ctx)
	l.tenants = append(l.tenants, tenantID)
	l.ctxErrs = append(l.ctxErrs, ctx.Err())
	if call.KeyOwnerTenantID == "" {
		l.t.Errorf("probe ledger call %q has no key owner tenant", call.CallKey)
	}
	return usagemodel.Entry{CallKey: call.CallKey}, l.err == nil, l.err
}

func chatProbeModel(baseURL string) model.ResolvedModel {
	return model.ResolvedModel{
		ProviderID: uuid.New(), ProviderKind: model.KindOpenRouter, BaseURL: baseURL + "/api/v1", APIKey: "k", ModelRef: "vendor/m",
		Capabilities: []model.Capability{model.CapabilityChat}, ProviderTenantID: "owner-x",
	}
}

func TestProbe_RecordsAProbeEntry(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "OK", InputTokens: 4, OutputTokens: 1})
	resolved := chatProbeModel(server.URL)
	ledger := &probeLedger{t: t}
	probe := service.NewModelProbeService(fakeProbeResolver{resolved}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}),
		&recordedCalls{}, ledger, time.Second, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.NoError(t, err)
	require.Len(t, ledger.calls, 1)
	call := ledger.calls[0]
	require.Nil(t, call.RunID, "a probe belongs to no run")
	require.Nil(t, call.ConversationID)
	require.True(t, strings.HasPrefix(call.CallKey, "probe:"), call.CallKey)
	require.Equal(t, "probe", call.Role)
	require.Equal(t, resolved.ProviderID, *call.ProviderID)
	require.Equal(t, "vendor/m", call.ModelRef)
	require.Equal(t, string(model.KindOpenRouter), call.Provider)
	require.Equal(t, int64(4), call.Usage.InputTokens)
	require.Equal(t, "owner-x", call.KeyOwnerTenantID, "the owner comes from the resolved provider")
	require.Empty(t, call.ErrorCode)
	require.Equal(t, 1, call.Attempts)
	require.Equal(t, tenant.PlatformID, ledger.tenants[0], "a probe is a platform call even without a tenant in ctx")
}

// R2: the Test button's money is spent even when it times out, so the write must outlive the probe's own deadline.
func TestProbe_AFailedOrTimedOutProbeIsRecordedToo(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "late", Hold: 5 * time.Second})
	ledger := &probeLedger{t: t}
	probe := service.NewModelProbeService(fakeProbeResolver{chatProbeModel(server.URL)}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}),
		&recordedCalls{}, ledger, 50*time.Millisecond, discardLog)

	_, err := probe.Probe(context.Background(), uuid.New())

	require.Error(t, err)
	require.Len(t, ledger.calls, 1)
	require.NotEmpty(t, ledger.calls[0].ErrorCode)
	require.NoError(t, ledger.ctxErrs[0], "the ledger write must not run on the expired probe context")
}

func TestProbe_LedgerFailureIsLoggedOnceAndNeverFailsTheProbe(t *testing.T) {
	server := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "OK"})
	var logs bytes.Buffer
	ledger := &probeLedger{t: t, err: stderrors.New("db down")}
	probe := service.NewModelProbeService(fakeProbeResolver{chatProbeModel(server.URL)}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}),
		&recordedCalls{}, ledger, time.Second, slog.New(slog.NewJSONHandler(&logs, nil)))

	_, err := probe.Probe(context.Background(), uuid.New())

	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(logs.String(), "model probe ledger write failed"))
}

// 4.1-2 ruling: both probe paths (chat and decision) name the key's owner.
func TestProbe_EveryPathNamesTheKeyOwner(t *testing.T) {
	chat := genkitxtest.NewOpenAIServer(t, genkitxtest.Turn{Text: "OK"})
	decision := genkitxtest.NewDecisionsServer(t, map[string]any{"greeting": map[string]any{"type": "noul", "noul": 0.97}})
	decisionModel := chatProbeModel(decision.URL)
	decisionModel.Capabilities = []model.Capability{model.CapabilityDecision}
	for name, resolved := range map[string]model.ResolvedModel{"chat": chatProbeModel(chat.URL), "decision": decisionModel} {
		t.Run(name, func(t *testing.T) {
			ledger := &probeLedger{t: t}
			probe := service.NewModelProbeService(fakeProbeResolver{resolved}, genkitx.NewModelRegistry(genkitx.Config{CacheSize: 1}),
				&recordedCalls{}, ledger, time.Second, discardLog)

			_, err := probe.Probe(context.Background(), uuid.New())

			require.NoError(t, err)
			require.Len(t, ledger.calls, 1)
			require.Equal(t, "owner-x", ledger.calls[0].KeyOwnerTenantID)
		})
	}
}
