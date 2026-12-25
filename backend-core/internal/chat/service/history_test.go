package service

import (
	"fmt"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/stretchr/testify/require"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

// historyFromParts is the model's view of a conversation whose only message is an assistant message with these stored
// parts.
func historyFromParts(t *testing.T, parts string) []*ai.Message {
	t.Helper()
	r := &run{history: convmodel.History{Messages: []convmodel.Message{{ID: "asst_1", Role: convmodel.RoleAssistant, Seq: 1, Parts: []byte(parts)}}}}
	return r.initialMessages()
}

func TestHistory_DeniedToolPartsBecomeDeniedResponses(t *testing.T) {
	msgs := historyFromParts(t, `[{"type":"dynamic-tool","toolCallId":"c1","toolName":"app_s_t","state":"output-denied",
	  "input":{"title":"a"},"approval":{"id":"appr_1","approved":false,"reason":"superseded"}}]`)

	require.Len(t, msgs, 2)
	require.Equal(t, "app_s_t", msgs[0].Content[0].ToolRequest.Name)
	require.Equal(t, "c1", msgs[0].Content[0].ToolRequest.Ref)
	require.Equal(t, map[string]any{"title": "a"}, msgs[0].Content[0].ToolRequest.Input)
	require.Equal(t, ai.RoleModel, msgs[0].Role)
	require.Equal(t, ai.RoleTool, msgs[1].Role)
	response := msgs[1].Content[0].ToolResponse
	require.Equal(t, "c1", response.Ref, "the response answers the request it follows")
	require.Contains(t, fmt.Sprint(response.Output), "TOOL_APPROVAL_DENIED")
	require.Contains(t, fmt.Sprint(response.Output), "superseded", "the model learns why the call never ran")
}

func TestHistory_ApprovalRequestedPartsAreSkipped(t *testing.T) {
	msgs := historyFromParts(t, `[{"type":"dynamic-tool","toolCallId":"c1","toolName":"app_s_t","state":"approval-requested","input":{},"approval":{"id":"a"}}]`)

	require.Empty(t, msgs, "a dangling request would leave the model a call without a response")
}

// The request rides in the model turn next to the text that introduced it, and the tool message follows at once, so the
// provider never sees a call without its response or a response without its call.
func TestHistory_TextAndADeniedCallStayInOneModelTurn(t *testing.T) {
	msgs := historyFromParts(t, `[{"type":"text","text":"Tôi sẽ tạo ghi chú."},
	  {"type":"dynamic-tool","toolCallId":"c1","toolName":"app_s_t","state":"output-denied","input":{},"approval":{"id":"a","approved":false,"reason":"expired"}},
	  {"type":"dynamic-tool","toolCallId":"c2","toolName":"app_s_u","state":"output-denied","input":{},"approval":{"id":"b","approved":false,"reason":"expired"}}]`)

	require.Len(t, msgs, 2)
	require.Equal(t, ai.RoleModel, msgs[0].Role)
	require.Len(t, msgs[0].Content, 3)
	require.Equal(t, "Tôi sẽ tạo ghi chú.", msgs[0].Content[0].Text)
	require.Equal(t, "c1", msgs[0].Content[1].ToolRequest.Ref)
	require.Equal(t, "c2", msgs[0].Content[2].ToolRequest.Ref)
	require.Equal(t, ai.RoleTool, msgs[1].Role)
	require.Len(t, msgs[1].Content, 2, "one response per request, in request order")
	require.Equal(t, "c1", msgs[1].Content[0].ToolResponse.Ref)
	require.Equal(t, "c2", msgs[1].Content[1].ToolResponse.Ref)
}

// An owner's denial in a continuation is stored `output-denied` too, with no reason: the response is still a denial.
func TestHistory_AnOwnerDenialWithoutAReasonStillReadsAsDenied(t *testing.T) {
	msgs := historyFromParts(t, `[{"type":"dynamic-tool","toolCallId":"c1","toolName":"app_s_t","state":"output-denied","input":{"x":1},"approval":{"id":"a","approved":false}}]`)

	require.Len(t, msgs, 2)
	output := fmt.Sprint(msgs[1].Content[0].ToolResponse.Output)
	require.Contains(t, output, "TOOL_APPROVAL_DENIED")
	require.NotContains(t, output, "reason")
}

func TestHistory_OtherToolStatesStayInvisibleToTheModel(t *testing.T) {
	msgs := historyFromParts(t, `[{"type":"text","text":"Xong."},
	  {"type":"dynamic-tool","toolCallId":"c1","toolName":"kb_search","state":"output-available","input":{},"output":{}},
	  {"type":"dynamic-tool","toolCallId":"c2","toolName":"app_s_t","state":"approval-responded","input":{},"approval":{"id":"a","approved":true}}]`)

	require.Len(t, msgs, 1)
	require.Equal(t, "Xong.", msgs[0].Text())
}

func TestHistory_ADeniedPartWithoutACallIDOrNameIsLeftOut(t *testing.T) {
	msgs := historyFromParts(t, `[{"type":"dynamic-tool","state":"output-denied","input":{}}]`)

	require.Empty(t, msgs, "a request the provider cannot match to a response is worse than none")
}
