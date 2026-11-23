package dto_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	approvalmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/dto"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func decode(t *testing.T, raw string) dto.ChatRequest {
	t.Helper()
	var request dto.ChatRequest
	require.NoError(t, json.Unmarshal([]byte(raw), &request))
	return request
}

func TestChatRequest_SubmitKeepsOnlyTextParts(t *testing.T) {
	user := uuid.New()
	request := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","agentId":"4d3a9e5c-0000-4000-8000-000000000004",
		"trigger":"submit-message","message":{"id":"u1","role":"user","parts":[{"type":"text","text":"Xin "},{"type":"text","text":"chào"}]}}`)

	out, err := request.ToModel(user, errors.LangVI)

	require.NoError(t, err)
	require.Equal(t, model.TriggerSubmit, out.Trigger)
	require.Equal(t, "Xin chào", out.Message.Text)
	require.JSONEq(t, `[{"type":"text","text":"Xin chào"}]`, string(out.Message.Parts))
	require.Equal(t, user, out.UserID)
	require.NotNil(t, out.AgentID)
}

// M5 deliberately changes the old contract that refused every file part: a file part whose url is `attachment:<uuid>` is
// the reference of an uploaded attachment (ruling R7). Any other url scheme stays refused, and so does an assistant message.
func TestChatRequest_AcceptsAttachmentFilePartsAndRejectsAssistantMessages(t *testing.T) {
	id := uuid.New()
	file := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
		"message":{"id":"u1","role":"user","parts":[{"type":"text","text":"đọc giúp"},
			{"type":"file","url":"attachment:`+id.String()+`","mediaType":"application/pdf","filename":"Báo cáo.pdf"}]}}`)
	out, err := file.ToModel(uuid.New(), errors.LangVI)
	require.NoError(t, err)
	require.Equal(t, "đọc giúp", out.Message.Text)
	require.Equal(t, []model.FilePart{{AttachmentID: id, Name: "Báo cáo.pdf", MediaType: "application/pdf"}}, out.Message.Files)
	require.JSONEq(t, `[{"type":"text","text":"đọc giúp"},{"type":"file","mediaType":"application/pdf","filename":"Báo cáo.pdf","url":"attachment:`+id.String()+`"}]`,
		string(out.Message.Parts), "the stored parts keep the reference, never client JSON verbatim")

	for _, url := range []string{"https://evil.test/a.pdf", "data:application/pdf;base64,AAAA", "attachment:not-a-uuid", "attachment:", "x"} {
		bad := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
			"message":{"id":"u1","role":"user","parts":[{"type":"file","url":"`+url+`","mediaType":"image/png"}]}}`)
		_, err := bad.ToModel(uuid.New(), errors.LangVI)
		require.ErrorIs(t, err, errors.ErrValidationFailed, url)
		require.Contains(t, errors.ToAppError(err).Details, "fields", url)
	}

	assistant := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
		"message":{"id":"a1","role":"assistant","parts":[{"type":"text","text":"x"}]}}`)
	_, err = assistant.ToModel(uuid.New(), errors.LangVI)
	require.ErrorIs(t, err, errors.ErrValidationFailed)
}

func TestChatRequest_KeepsEveryFilePartForTheLimitCheck(t *testing.T) {
	parts := ""
	for i := 0; i < 21; i++ {
		parts += `,{"type":"file","url":"attachment:` + uuid.NewString() + `","mediaType":"text/plain","filename":"f.txt"}`
	}
	request := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
		"message":{"id":"u1","role":"user","parts":[{"type":"text","text":"x"}`+parts+`]}}`)
	out, err := request.ToModel(uuid.New(), errors.LangVI)
	require.NoError(t, err, "the per-message limit is configuration, so the run service enforces it")
	require.Len(t, out.Message.Files, 21)
}

func TestChatRequest_RegenerateNeedsOnlyTheMessageID(t *testing.T) {
	request := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"regenerate-message","messageId":"m-9"}`)
	out, err := request.ToModel(uuid.New(), errors.LangEN)
	require.NoError(t, err)
	require.Equal(t, model.TriggerRegenerate, out.Trigger)
	require.Equal(t, "m-9", out.MessageID)
	require.Equal(t, errors.LangEN, out.Lang)
}

func TestChatRequest_CarriesTheRequestedModel(t *testing.T) {
	modelID := uuid.New()
	request := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"regenerate-message","messageId":"m-9","modelId":"`+modelID.String()+`"}`)
	out, err := request.ToModel(uuid.New(), errors.LangVI)
	require.NoError(t, err)
	require.Equal(t, &modelID, out.ModelID)
}

func TestChatRequest_AFilePartInAnUnknownShapeStillOnlyFailsValidation(t *testing.T) {
	var request dto.ChatRequest
	require.NoError(t, json.Unmarshal([]byte(`{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
		"message":{"id":"u1","role":"user","parts":[{"type":"step-start"}]}}`), &request))
	_, err := request.ToModel(uuid.New(), errors.LangVI)
	require.ErrorIs(t, err, errors.ErrValidationFailed)
}

// A body without `id` decodes to the nil UUID; accepting it would create a conversation with that id for whoever
// sends such a body first (OpenAPI marks id required).
func TestChatRequest_TheConversationIDIsRequired(t *testing.T) {
	for _, raw := range []string{
		`{"trigger":"submit-message","message":{"id":"u1","role":"user","parts":[{"type":"text","text":"x"}]}}`,
		`{"id":"00000000-0000-0000-0000-000000000000","trigger":"regenerate-message","messageId":"m-9"}`,
	} {
		_, err := decode(t, raw).ToModel(uuid.New(), errors.LangVI)
		require.ErrorIs(t, err, errors.ErrValidationFailed, raw)
	}
}

func continuationDecision(approvalID, callID string, approved bool) string {
	return fmt.Sprintf(`{"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":%q,"state":"approval-responded",`+
		`"approval":{"id":%q,"approved":%t}}`, callID, approvalID, approved)
}

func TestToModel_AssistantContinuationReadsDecisions(t *testing.T) {
	raw := `{"id":"8a6b1c4e-0f2d-4b7a-9c3e-5d1f2a3b4c5d","trigger":"submit-message","messageId":"asst_1",
	  "message":{"id":"asst_1","role":"assistant","parts":[
	    {"type":"text","text":"Tôi sẽ tạo ghi chú."},
	    {"type":"dynamic-tool","toolName":"app_sample_create_note","toolCallId":"call_1","state":"approval-responded",
	     "input":{"title":"Mua sữa"},"approval":{"id":"appr_1","approved":true,"reason":"always-allow"}},
	    {"type":"tool-app_sample_delete_note","toolCallId":"call_2","state":"approval-responded",
	     "approval":{"id":"appr_2","approved":false}}]}}`
	var req dto.ChatRequest
	require.NoError(t, json.Unmarshal([]byte(raw), &req))
	out, err := req.ToModel(uuid.New(), errors.LangVI)
	require.NoError(t, err)
	require.Equal(t, &model.Continuation{AssistantMessageID: "asst_1", Decisions: []approvalmodel.Decision{
		{ApprovalID: "appr_1", ToolCallID: "call_1", Approved: true, Always: true},
		{ApprovalID: "appr_2", ToolCallID: "call_2", Approved: false},
	}}, out.Continuation)
	require.Empty(t, out.Message.Text, "assistant text never becomes a user message")
	require.Empty(t, out.Message.Parts)
}

func TestToModel_ContinuationRejections(t *testing.T) {
	for name, msg := range map[string]string{
		"no decisions":       `{"id":"asst_1","role":"assistant","parts":[{"type":"text","text":"x"}]}`,
		"messageId mismatch": `{"id":"asst_9","role":"assistant","parts":[` + continuationDecision("appr_1", "call_1", true) + `]}`,
		"always with deny": `{"id":"asst_1","role":"assistant","parts":[{"type":"dynamic-tool","toolCallId":"c","state":"approval-responded",` +
			`"approval":{"id":"a","approved":false,"reason":"always-allow"}}]}`,
		"duplicate approval": `{"id":"asst_1","role":"assistant","parts":[` + continuationDecision("appr_1", "call_1", true) + `,` +
			continuationDecision("appr_1", "call_1", false) + `]}`,
		"duplicate tool call": `{"id":"asst_1","role":"assistant","parts":[` + continuationDecision("appr_1", "call_1", true) + `,` +
			continuationDecision("appr_2", "call_1", false) + `]}`,
		"approved missing": `{"id":"asst_1","role":"assistant","parts":[{"type":"dynamic-tool","toolCallId":"c","state":"approval-responded",` +
			`"approval":{"id":"a"}}]}`,
		"empty approval id": `{"id":"asst_1","role":"assistant","parts":[{"type":"dynamic-tool","toolCallId":"c","state":"approval-responded",` +
			`"approval":{"id":"","approved":true}}]}`,
		"empty tool call id": `{"id":"asst_1","role":"assistant","parts":[{"type":"dynamic-tool","toolCallId":"","state":"approval-responded",` +
			`"approval":{"id":"a","approved":true}}]}`,
		"approval absent": `{"id":"asst_1","role":"assistant","parts":[{"type":"dynamic-tool","toolCallId":"c","state":"approval-responded"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			req := dto.ChatRequest{ID: uuid.New(), Trigger: "submit-message", MessageID: "asst_1"}
			require.NoError(t, json.Unmarshal([]byte(msg), &req.Message))
			_, err := req.ToModel(uuid.New(), errors.LangVI)
			require.ErrorIs(t, err, errors.ErrValidationFailed, name)
		})
	}
}
