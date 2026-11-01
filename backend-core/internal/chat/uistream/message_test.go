package uistream_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
)

// B2-6: the stored parts are exactly the parts the AI SDK builds from the same chunks.
func TestMessageBuilder_BuildsTheMessageTheAISDKBuilds(t *testing.T) {
	builder := uistream.NewMessageBuilder()
	for _, event := range kbRunEvents() {
		builder.Apply(event)
	}
	parts, err := builder.Parts()
	require.NoError(t, err)

	golden, err := os.ReadFile("testdata/kb-run.message.json")
	require.NoError(t, err)
	want := extractField(t, golden, "parts")
	require.JSONEq(t, want, string(parts))
	require.JSONEq(t, extractField(t, golden, "metadata"), string(builder.Metadata()))
}

func TestMessageBuilder_ClosesOpenTextWhenTheRunStopsMidAnswer(t *testing.T) {
	builder := uistream.NewMessageBuilder()
	builder.Apply(model.Start{MessageID: "m", RunID: uuid.New()})
	builder.Apply(model.TextStart{ID: "t1"})
	builder.Apply(model.TextDelta{ID: "t1", Delta: "Một nửa"})

	parts, err := builder.Parts()

	require.NoError(t, err)
	require.JSONEq(t, `[{"type":"text","text":"Một nửa","state":"done"}]`, string(parts))
}

// R10: the regeneration is one more part after the answer; the answer's own text part is never edited or removed.
func TestMessageBuilder_KeepsTheOriginalTextPartAndAppendsTheRegeneratedPart(t *testing.T) {
	builder := uistream.NewMessageBuilder()
	for _, event := range []model.Event{
		model.Start{MessageID: "m", RunID: uuid.New()},
		model.TextStart{ID: "t1"}, model.TextDelta{ID: "t1", Delta: "500k"}, model.TextEnd{ID: "t1"},
		model.CitationFlags{Flags: []model.CitationFlag{{SourceID: "S1", Claim: "500k", Probability: 0.2}}},
		model.CitationRegenerated{Text: "400k", FlagsBefore: 1},
	} {
		builder.Apply(event)
	}

	raw, err := builder.Parts()

	require.NoError(t, err)
	var parts []map[string]any
	require.NoError(t, json.Unmarshal(raw, &parts))
	require.Equal(t, "text", parts[0]["type"])
	require.Equal(t, "500k", parts[0]["text"], "untouched")
	last := parts[len(parts)-1]
	require.Equal(t, "data-citation-regenerated", last["type"])
	require.Equal(t, "400k", last["data"].(map[string]any)["text"])
}

func extractField(t *testing.T, raw []byte, field string) string {
	t.Helper()
	var doc map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &doc))
	return string(doc[field])
}

func TestMessageBuilder_ApprovalRequestedPart(t *testing.T) {
	builder := uistream.NewMessageBuilder()
	for _, event := range parkEvents() {
		builder.Apply(event)
	}

	parts, err := builder.Parts()

	require.NoError(t, err)
	require.JSONEq(t, `[
		{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"call_1","state":"approval-requested",
		 "input":{"title":"Mua sữa"},"approval":{"id":"`+goldenApprovalID+`"},"toolMetadata":{"line":"app","source":"Sample"}},
		{"type":"data-usage","id":"`+goldenRunID+`-usage","data":{"runId":"`+goldenRunID+`","inputTokens":120,"outputTokens":8,
		 "costUsd":0.0001,"ttftMs":300,"durationMs":900,"contextWindow":128000}}]`, string(parts))
}
