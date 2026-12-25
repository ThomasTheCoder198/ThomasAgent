package dto

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	widgetmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

func TestPublicMessages_RemovePrivatePartsAndMetadata(t *testing.T) {
	messages := []model.Message{{ID: "answer", Role: "assistant", Parts: json.RawMessage(`[{"type":"text","text":"Answer"},{"type":"reasoning","text":"private"},{"type":"dynamic-tool","toolCallId":"call","toolName":"Search","state":"output-available","input":{"secret":true}},{"type":"source-document","providerMetadata":{"thomas":{"snippet":"Excerpt","fileId":"private"}}}]`), Metadata: json.RawMessage(`{"runId":"run","usage":{"private":true}}`)}}
	public := NewPublicMessageResponses(messages, widgetmodel.CitationSnippet)
	require.JSONEq(t, `[{"type":"text","text":"Answer"},{"type":"dynamic-tool","toolCallId":"call","toolName":"Search","state":"output-available"},{"type":"source-document","providerMetadata":{"thomas":{"snippet":"Excerpt"}}}]`, string(public[0].Parts))
	require.JSONEq(t, `{"runId":"run"}`, string(public[0].Metadata))
	operator := NewVisitorMessageResponses(messages)
	require.Equal(t, messages[0].Parts, operator[0].Parts)
	require.Equal(t, messages[0].Metadata, operator[0].Metadata)
}
