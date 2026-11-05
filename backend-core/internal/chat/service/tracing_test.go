package service_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const tracedQuestion = "Chính sách hoàn tiền bí mật?"

func withTracing(exporter *tracetest.InMemoryExporter, content bool) func(*harness) {
	return func(h *harness) {
		h.deps.Tracer = sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter)).Tracer("test")
		h.deps.LogContent = content
	}
}

func tracedRun(t *testing.T, content bool) (*harness, tracetest.SpanStubs) {
	t.Helper()
	exporter := tracetest.NewInMemoryExporter()
	h := newHarness(t, withTracing(exporter, content))
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}, InputTokens: 100, OutputTokens: 10},
		genkitxtest.Turn{Text: "Trong 7 ngày [1].", InputTokens: 300, OutputTokens: 20},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, "Hoàn tiền trong 7 ngày."}), nil
	}
	_, err := h.execute(t, tenant.WithID(context.Background(), "org-a"), tracedQuestion)
	require.NoError(t, err)
	return h, exporter.GetSpans()
}

func spansNamed(spans tracetest.SpanStubs, name string) []tracetest.SpanStub {
	var out []tracetest.SpanStub
	for _, span := range spans {
		if span.Name == name {
			out = append(out, span)
		}
	}
	return out
}

func attrs(span tracetest.SpanStub) map[attribute.Key]attribute.Value {
	out := map[attribute.Key]attribute.Value{}
	for _, kv := range span.Attributes {
		out[kv.Key] = kv.Value
	}
	return out
}

func TestTracing_RunHasLLMAndToolChildren(t *testing.T) {
	h, spans := tracedRun(t, false)

	runs := spansNamed(spans, "chat.run")
	require.Len(t, runs, 1)
	run := attrs(runs[0])
	require.Equal(t, "AGENT", run["openinference.span.kind"].AsString())
	require.Equal(t, "org-a", run["org_id"].AsString())
	require.Equal(t, "completed", run["thomas.run_status"].AsString())
	require.Equal(t, testRequestID, run["request_id"].AsString(), "the stored request id of the request that began the run")
	require.Equal(t, h.run.ID.String(), run["run_id"].AsString())
	require.Equal(t, "test/chat", run["llm.model_name"].AsString())
	llm := spansNamed(spans, "llm.call")
	require.Len(t, llm, 2)
	for _, span := range llm {
		require.Equal(t, runs[0].SpanContext.SpanID(), span.Parent.SpanID())
		require.Equal(t, "LLM", attrs(span)["openinference.span.kind"].AsString())
		require.Equal(t, "chat.default", attrs(span)["thomas.role"].AsString())
		require.Equal(t, testRequestID, attrs(span)["request_id"].AsString())
	}
	require.Equal(t, int64(300), attrs(llm[1])["llm.token_count.prompt"].AsInt64())
	tools := spansNamed(spans, "tool.call")
	require.Len(t, tools, 1)
	require.Equal(t, "kb_search", attrs(tools[0])["tool.name"].AsString())
	require.Equal(t, runs[0].SpanContext.SpanID(), tools[0].Parent.SpanID())
	require.False(t, tools[0].StartTime.After(tools[0].EndTime), "the tool span covers the ragx call")
}

func TestTracing_AFailedToolMarksOnlyItsSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	h := newHarness(t, withTracing(exporter, false))
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền")}},
		genkitxtest.Turn{Text: "Không tìm được tài liệu."},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return nil, errors.ErrRagxUnavailable
	}
	_, err := h.execute(t, tenant.WithID(context.Background(), "org-a"), tracedQuestion)
	require.NoError(t, err)

	tools := spansNamed(exporter.GetSpans(), "tool.call")
	require.Len(t, tools, 1)
	require.Equal(t, "RAGX_UNAVAILABLE", attrs(tools[0])["error_code"].AsString())
	require.Equal(t, "completed", attrs(spansNamed(exporter.GetSpans(), "chat.run")[0])["thomas.run_status"].AsString())
}

// R14 and B2-4: content only with the switch on; the provider key never.
func TestTracing_ContentFollowsTheSwitch(t *testing.T) {
	_, off := tracedRun(t, false)
	for _, span := range off {
		_, hasInput := attrs(span)["input.value"]
		require.False(t, hasInput, span.Name)
		_, hasOutput := attrs(span)["output.value"]
		require.False(t, hasOutput, span.Name)
	}

	h, on := tracedRun(t, true)
	last := spansNamed(on, "llm.call")[1]
	require.Equal(t, tracedQuestion, attrs(last)["input.value"].AsString())
	require.Equal(t, "Trong 7 ngày [1].", attrs(last)["output.value"].AsString())
	require.Equal(t, tracedQuestion, h.llm.calls[1].Content.Prompt, "the same switch fills llm.call content")
	for _, span := range on {
		for _, kv := range span.Attributes {
			require.NotContains(t, kv.Value.String(), "sk-test-key", span.Name)
		}
	}
	for _, tool := range spansNamed(on, "tool.call") {
		_, hasInput := attrs(tool)["input.value"]
		require.False(t, hasInput, "tool payloads are document content and never go on a span")
	}
}

func TestTracing_ContentUsesCallLogRedactionAndLimit(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	h := newHarness(t, withTracing(exporter, true))
	h.deps.LogContentMaxBytes = 24
	h.server.Push(genkitxtest.Turn{Text: "sk-abcdef0123456789"})
	_, err := h.execute(t, tenant.WithID(context.Background(), "org-a"), "bearer super-secret-value")
	require.NoError(t, err)

	for _, span := range exporter.GetSpans() {
		for _, key := range []attribute.Key{"input.value", "output.value"} {
			value, ok := attrs(span)[key]
			if !ok {
				continue
			}
			require.NotContains(t, value.AsString(), "super-secret-value", span.Name)
			require.NotContains(t, value.AsString(), "sk-abcdef0123456789", span.Name)
			require.LessOrEqual(t, len(value.AsString()), 24, span.Name)
			require.Contains(t, value.AsString(), "[REDACTED]", span.Name)
		}
	}
}

func TestTracing_SaveFailureMarksRunSpanFailed(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	h := newHarness(t, withTracing(exporter, false))
	h.store.finishErr = func(_ context.Context, assistant convmodel.Message) error {
		if assistant.ID != "" {
			return errors.ErrInternalError
		}
		return nil
	}
	h.server.Push(genkitxtest.Turn{Text: "Ð”Ð°."})
	_, err := h.execute(t, tenant.WithID(context.Background(), "org-a"), "ÐŸÑ€Ð¾Ð²ÐµÑ€ÑŒ.")
	require.NoError(t, err)

	run := spansNamed(exporter.GetSpans(), "chat.run")[0]
	require.Equal(t, "failed", attrs(run)["thomas.run_status"].AsString())
	require.Equal(t, "INTERNAL_ERROR", attrs(run)["error_code"].AsString())
}

func TestTracing_ContentStaysOffTheLogWithoutTheSwitch(t *testing.T) {
	h, _ := tracedRun(t, false)
	for _, call := range h.llm.calls {
		require.Empty(t, call.Content.Prompt)
		require.Empty(t, call.Content.Response)
	}
}

func TestTrace_ToolSpanCarriesSourceAndPolicy(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	h := newHarness(t, withTracing(exporter, false))
	h.appTools.offer(offeredFixture("sample", "echo_time", appmodel.PolicyAuto))
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "hoàn tiền"), {ID: "call_2", Name: "app_sample_echo_time", Arguments: "{}"}}},
		genkitxtest.Turn{Text: "ok"},
	)
	h.kbReturnsOneSource()
	_, err := h.execute(t, tenant.WithID(context.Background(), "org-a"), tracedQuestion)
	require.NoError(t, err)

	bySource := map[string]tracetest.SpanStub{}
	for _, span := range spansNamed(exporter.GetSpans(), "tool.call") {
		bySource[attrs(span)["tool.source"].AsString()] = span
	}
	require.Len(t, bySource, 2)
	app, kb := attrs(bySource["app"]), attrs(bySource["kb"])
	require.Equal(t, "app_sample_echo_time", app["tool.name"].AsString())
	require.Equal(t, "auto", app["tool.policy"].AsString())
	require.Equal(t, "kb_search", kb["tool.name"].AsString())
	require.Equal(t, "auto", kb["tool.policy"].AsString(), "KB tools are always auto (R7)")
	for _, kv := range bySource["app"].Attributes {
		require.NotContains(t, kv.Value.String(), "{}", "tool payloads never go on a span")
	}
}

func TestTracing_RunCarriesItsStoredChannel(t *testing.T) {
	for _, channel := range []string{"app", "widget"} {
		t.Run(channel, func(t *testing.T) {
			exporter := tracetest.NewInMemoryExporter()
			options := []func(*harness){withTracing(exporter, false)}
			if channel == "widget" {
				options = append(options, asWidgetRun)
			}
			h := newHarness(t, options...)
			h.server.Push(genkitxtest.Turn{Text: "ok"})
			_, err := h.execute(t, tenantContext(), "hello")
			require.NoError(t, err)
			runs := spansNamed(exporter.GetSpans(), "chat.run")
			require.Len(t, runs, 1)
			require.Equal(t, channel, attrs(runs[0])["thomas.channel"].AsString())
		})
	}
}
