package dto

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

func TestPublicMessages_RemovePrivatePartsAndMetadata(t *testing.T) {
	messages := []model.Message{{ID: "answer", Role: "assistant", Parts: json.RawMessage(`[{"type":"text","text":"Answer"},{"type":"reasoning","text":"private"},{"type":"dynamic-tool","input":{"secret":true}},{"type":"source-document","providerMetadata":{"fileId":"private"}}]`), Metadata: json.RawMessage(`{"usage":{"private":true}}`)}}
	public := NewPublicMessageResponses(messages)
	require.JSONEq(t, `[{"type":"text","text":"Answer"}]`, string(public[0].Parts))
	require.JSONEq(t, `{}`, string(public[0].Metadata))
	operator := NewVisitorMessageResponses(messages)
	require.Equal(t, messages[0].Parts, operator[0].Parts)
	require.Equal(t, messages[0].Metadata, operator[0].Metadata)
}
