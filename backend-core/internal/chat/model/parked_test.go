package model_test

import (
	"encoding/json"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
)

func TestParkedRun_JSONRoundTripKeepsToolBindings(t *testing.T) {
	in := model.ParkedRun{
		Version: 1,
		Messages: []*ai.Message{
			ai.NewModelMessage(ai.NewReasoningPart("think", nil), ai.NewToolRequestPart(&ai.ToolRequest{Name: "app_sample_create_note", Ref: "call_1", Input: map[string]any{"title": "a"}})),
		},
		PartialResponses: []*ai.Part{nil, ai.NewToolResponsePart(&ai.ToolResponse{Name: "kb_search", Ref: "call_2", Output: "x"})},
		NextSource:       3, StepsUsed: 2, ChainCostUSD: 0.25, OriginRunID: uuid.MustParse("11111111-1111-1111-1111-111111111111"),
	}
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	var out model.ParkedRun
	require.NoError(t, json.Unmarshal(raw, &out))
	req := out.Messages[0].Content[1].ToolRequest
	require.Equal(t, "call_1", req.Ref)
	require.Equal(t, "app_sample_create_note", req.Name)
	require.Equal(t, map[string]any{"title": "a"}, req.Input)
	require.True(t, out.Messages[0].Content[0].IsReasoning())
	require.Nil(t, out.PartialResponses[0])
	require.Equal(t, "call_2", out.PartialResponses[1].ToolResponse.Ref)
}
