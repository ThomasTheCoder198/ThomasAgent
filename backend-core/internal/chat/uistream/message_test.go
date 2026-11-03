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

// R12: a progress line (no key) is transient. The encoder still streams it; the stored message never carries it.
// A keyed status (mcp_unavailable, composio_unavailable) is evidence the run lost a source, so it stays: the
// frontend rebuilds the "could not reach" warning from the stored part after a reload.
func TestMessageBuilder_StoresOnlyKeyedStatusParts(t *testing.T) {
	builder := uistream.NewMessageBuilder()
	for _, event := range []model.Event{
		model.Start{MessageID: "m", RunID: uuid.New()},
		model.Status{Label: "Đang tìm trong KB…"},
		model.TextStart{ID: "t1"}, model.TextDelta{ID: "t1", Delta: "Xong"}, model.TextEnd{ID: "t1"},
		model.Status{Label: "Could not reach Notes", Key: model.StatusMCPUnavailable},
		model.Status{Label: "Could not reach Mail", Key: model.StatusComposioUnavailable},
		model.Usage{RunUsage: model.RunUsage{InputTokens: 10}},
	} {
		builder.Apply(event)
	}

	raw, err := builder.Parts()

	require.NoError(t, err)
	require.NotContains(t, string(raw), "Đang tìm trong KB")
	var parts []map[string]any
	require.NoError(t, json.Unmarshal(raw, &parts))
	var statuses []map[string]any
	for _, part := range parts {
		if part["type"] == "data-status" {
			statuses = append(statuses, part["data"].(map[string]any))
		}
	}
	require.Equal(t, []map[string]any{
		{"label": "Could not reach Notes", "key": "mcp_unavailable"},
		{"label": "Could not reach Mail", "key": "composio_unavailable"},
	}, statuses)
	require.Len(t, parts, 4, "text, usage and the two keyed statuses")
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

// storedParkedParts is what a parked run stored and BeginContinuation turned into `approval-responded`.
const storedParkedParts = `[
  {"type":"text","text":"Tôi sẽ tạo ghi chú.","state":"done"},
  {"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"call_1","state":"approval-responded",
   "input":{"title":"Mua sữa","count":12345678901234567890},"approval":{"id":"appr_1","approved":true},
   "toolMetadata":{"line":"app","source":"Sample"}},
  {"type":"dynamic-tool","toolName":"app_sample_delete_note","toolCallId":"call_2","state":"approval-responded",
   "approval":{"id":"appr_2","approved":false},"toolMetadata":{"line":"app","source":"Sample"}},
  {"type":"data-usage","id":"run-0-usage","data":{"inputTokens":10}}
]`

func TestResumeMessageBuilder_ContinuesTheStoredMessage(t *testing.T) {
	builder, err := uistream.ResumeMessageBuilder(json.RawMessage(storedParkedParts))
	require.NoError(t, err)
	runID := uuid.New()
	for _, event := range []model.Event{
		model.Start{MessageID: "asst_1", RunID: runID},
		model.ToolApprovalResponse{CallID: "call_1", ApprovalID: "appr_1", Approved: true, Line: model.LineApp, Source: "Sample"},
		model.ToolOutputAvailable{CallID: "call_1", Output: json.RawMessage(`{"id":"n1"}`), DurationMS: 7},
		model.ToolApprovalResponse{CallID: "call_2", ApprovalID: "appr_2", Approved: false, Line: model.LineApp, Source: "Sample"},
		model.ToolOutputDenied{CallID: "call_2"},
		model.TextStart{ID: "t1"}, model.TextDelta{ID: "t1", Delta: "Xong."}, model.TextEnd{ID: "t1"},
	} {
		builder.Apply(event)
	}

	parts, err := builder.Parts()

	require.NoError(t, err)
	var list []map[string]any
	require.NoError(t, json.Unmarshal(parts, &list))
	require.Len(t, list, 5, "the stored message goes on: nothing is duplicated, the new text is appended")
	require.Equal(t, "Tôi sẽ tạo ghi chú.", list[0]["text"])
	require.Equal(t, "output-available", list[1]["state"])
	require.JSONEq(t, `{"id":"appr_1","approved":true}`, string(mustMarshal(t, list[1]["approval"])), "approval is kept after the output")
	require.JSONEq(t, `{"id":"n1"}`, string(mustMarshal(t, list[1]["output"])))
	require.Equal(t, "output-denied", list[2]["state"])
	require.JSONEq(t, `{"id":"appr_2","approved":false}`, string(mustMarshal(t, list[2]["approval"])))
	require.Equal(t, "data-usage", list[3]["type"])
	require.Equal(t, "Xong.", list[4]["text"])
	require.Contains(t, string(parts), "12345678901234567890", "a big number of the stored input survives the round trip exactly")
	require.JSONEq(t, `{"runId":"`+runID.String()+`"}`, string(builder.Metadata()), "the message now points at the continuation's run")
}

func TestResumeMessageBuilder_ApprovalResponseMarksTheStoredPart(t *testing.T) {
	// A message still waiting (the continuation's own Begin has not rewritten it): the replayed response moves the part on.
	waiting := `[{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"call_1","state":"approval-requested","approval":{"id":"appr_1"}}]`
	builder, err := uistream.ResumeMessageBuilder(json.RawMessage(waiting))
	require.NoError(t, err)
	builder.Apply(model.ToolApprovalResponse{CallID: "call_1", ApprovalID: "appr_1", Approved: true})

	parts, err := builder.Parts()

	require.NoError(t, err)
	require.JSONEq(t, `[{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"call_1","state":"approval-responded",
		"approval":{"id":"appr_1","approved":true}}]`, string(parts))
}

func TestResumeMessageBuilder_RefusesPartsItCannotRead(t *testing.T) {
	_, err := uistream.ResumeMessageBuilder(json.RawMessage(`{"not":"a list"}`))
	require.Error(t, err)
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}
