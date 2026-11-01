package model_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

func TestCloseApprovalParts(t *testing.T) {
	in := `[{"type":"text","text":"x","state":"done"},
	  {"type":"dynamic-tool","toolCallId":"c1","toolName":"app_s_t","state":"approval-requested","approval":{"id":"appr_1"},"input":{}},
	  {"type":"dynamic-tool","toolCallId":"c2","toolName":"kb_search","state":"output-available","output":{}}]`
	out, err := model.CloseApprovalParts(json.RawMessage(in), model.CloseReasonExpired)
	require.NoError(t, err)
	require.JSONEq(t, `[{"type":"text","text":"x","state":"done"},
	  {"type":"dynamic-tool","toolCallId":"c1","toolName":"app_s_t","state":"output-denied","approval":{"id":"appr_1","approved":false,"reason":"expired"},"input":{}},
	  {"type":"dynamic-tool","toolCallId":"c2","toolName":"kb_search","state":"output-available","output":{}}]`, string(out))
}

func TestCloseApprovalParts_ReasonsAreTheNamedConstants(t *testing.T) {
	require.Equal(t, "expired", model.CloseReasonExpired)
	require.Equal(t, "stopped", model.CloseReasonStopped)
	require.Equal(t, "superseded", model.CloseReasonSuperseded)
}

func TestCloseApprovalParts_ClosesEveryWaitingPartAndKeepsNumbersExact(t *testing.T) {
	in := `[{"type":"dynamic-tool","toolCallId":"c1","state":"approval-requested","approval":{"id":"a1"},"input":{"n":12345678901234567890}},
	  {"type":"dynamic-tool","toolCallId":"c2","state":"approval-requested","approval":{"id":"a2"},"input":{}},
	  {"type":"dynamic-tool","toolCallId":"c3","state":"approval-responded","approval":{"id":"a3","approved":true},"input":{}}]`
	out, err := model.CloseApprovalParts(json.RawMessage(in), model.CloseReasonStopped)
	require.NoError(t, err)
	require.Contains(t, string(out), `12345678901234567890`, "a number the model sent is not rounded by the rewrite")
	require.JSONEq(t, `[{"type":"dynamic-tool","toolCallId":"c1","state":"output-denied","approval":{"id":"a1","approved":false,"reason":"stopped"},"input":{"n":12345678901234567890}},
	  {"type":"dynamic-tool","toolCallId":"c2","state":"output-denied","approval":{"id":"a2","approved":false,"reason":"stopped"},"input":{}},
	  {"type":"dynamic-tool","toolCallId":"c3","state":"approval-responded","approval":{"id":"a3","approved":true},"input":{}}]`, string(out),
		"a part that already has its answer is left alone")
}

func TestCloseApprovalParts_APartWithoutAnApprovalObjectStillCloses(t *testing.T) {
	out, err := model.CloseApprovalParts(json.RawMessage(`[{"type":"dynamic-tool","toolCallId":"c1","state":"approval-requested"}]`), model.CloseReasonSuperseded)
	require.NoError(t, err)
	require.JSONEq(t, `[{"type":"dynamic-tool","toolCallId":"c1","state":"output-denied","approval":{"approved":false,"reason":"superseded"}}]`, string(out))
}

func TestCloseApprovalParts_UnreadablePartsAreAnError(t *testing.T) {
	_, err := model.CloseApprovalParts(json.RawMessage(`{"not":"a list"}`), model.CloseReasonExpired)
	require.Error(t, err)
}
