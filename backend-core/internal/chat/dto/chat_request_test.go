package dto_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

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

func TestChatRequest_RejectsAttachmentsAndAssistantMessages(t *testing.T) {
	file := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
		"message":{"id":"u1","role":"user","parts":[{"type":"file","url":"x","mediaType":"image/png"}]}}`)
	_, err := file.ToModel(uuid.New(), errors.LangVI)
	require.ErrorIs(t, err, errors.ErrValidationFailed)

	assistant := decode(t, `{"id":"6f5cb07e-0000-4000-8000-000000000006","trigger":"submit-message",
		"message":{"id":"a1","role":"assistant","parts":[{"type":"text","text":"x"}]}}`)
	_, err = assistant.ToModel(uuid.New(), errors.LangVI)
	require.ErrorIs(t, err, errors.ErrValidationFailed)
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
