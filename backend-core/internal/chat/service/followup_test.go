package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	followUpQuestion  = "còn trong thử việc thì sao"
	followUpRewritten = "Nghỉ phép năm của nhân viên thử việc là bao nhiêu ngày?"
	followUpHintLabel = "Gợi ý tìm kiếm"
	standaloneMarker  = "ĐỘC_LẬP"
	rewriteKind       = "rewrite"
)

// withFollowUp turns the follow-up rewrite switch, which ships off, on or off for one test.
func withFollowUp(on bool) func(*harness) {
	return func(h *harness) {
		h.deps.Config.FollowUpRewriteEnabled = on
		h.deps.Config.FollowUpMaxOutputTokens = 128
	}
}

// seedExchange stores one finished turn of an already titled conversation, so no title call joins the request order.
func seedExchange(h *harness, user, assistant string) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.conv = convmodel.Conversation{Title: existingTitle}
	for _, m := range []struct{ role, text string }{{"user", user}, {"assistant", assistant}} {
		parts, _ := json.Marshal([]map[string]string{{"type": "text", "text": m.text}})
		h.store.messages = append(h.store.messages, convmodel.Message{
			ID: m.role + "-" + user, Seq: int64(len(h.store.messages) + 1), Role: m.role, Parts: parts,
		})
	}
}

// followUpHarness is the usual set-up: chat.fast under its own name, one earlier turn, the switch on.
func followUpHarness(t *testing.T, configure ...func(*harness)) *harness {
	t.Helper()
	h := newHarness(t, append([]func(*harness){withFast, withFastRef, withFollowUp(true)}, configure...)...)
	seedExchange(h, "nghỉ phép bao nhiêu ngày", "12 ngày")
	return h
}

// lastUserMessage is the whole text of the last user message a request carried, its parts joined.
func lastUserMessage(t *testing.T, request genkitxtest.Request) string {
	t.Helper()
	messages := request.Body["messages"].([]any)
	for i := len(messages) - 1; i >= 0; i-- {
		message := messages[i].(map[string]any)
		if message["role"] != "user" {
			continue
		}
		switch content := message["content"].(type) {
		case string:
			return content
		case []any:
			var b strings.Builder
			for _, p := range content {
				if part, ok := p.(map[string]any); ok && part["type"] == "text" {
					b.WriteString(part["text"].(string))
				}
			}
			return b.String()
		}
	}
	t.Fatal("no user message in the request")
	return ""
}

func fastRequests(h *harness) []genkitxtest.Request {
	var out []genkitxtest.Request
	for _, request := range h.server.Requests() {
		if requestModel(request) == fastModelRef {
			out = append(out, request)
		}
	}
	return out
}

func TestFollowUp_AddsAnInMemoryHintAndStoresTheUserTextAsTyped(t *testing.T) {
	h := followUpHarness(t)
	h.server.Push(genkitxtest.Turn{Text: followUpRewritten}, genkitxtest.Turn{Text: "6 ngày"})

	events := h.runAll(t, followUpQuestion)

	requests := h.server.Requests()
	require.Len(t, requests, 2, "one rewrite call, one answer")
	require.Equal(t, fastModelRef, requestModel(requests[0]), "chat.fast rewrites")
	rewritePrompt := toJSON(t, requests[0].Body["messages"])
	for _, want := range []string{"Người dùng: nghỉ phép bao nhiêu ngày", "Trợ lý: 12 ngày", "Câu mới nhất: " + followUpQuestion} {
		require.Contains(t, rewritePrompt, want)
	}
	require.Equal(t, defaultModelRef, requestModel(requests[1]), "chat.default answers")
	asked := lastUserMessage(t, requests[1])
	require.True(t, strings.HasPrefix(asked, followUpQuestion), "the user's text stays the prefix")
	require.Contains(t, asked, followUpHintLabel)
	require.Contains(t, asked, followUpRewritten)
	require.Equal(t, "6 ngày", answerText(events))

	stored := toJSON(t, h.store.messages)
	require.NotContains(t, stored, followUpHintLabel, "the hint is memory only: no stored message carries it")
	require.Contains(t, stored, followUpQuestion)
	require.Equal(t, "success", stepOutcome(h, rewriteKind))
	require.JSONEq(t, `{"kind":"followup","standalone":false}`, string(stepDetails(h, rewriteKind)[0]), "metadata only (M4 R7)")
	require.NotContains(t, string(stepDetails(h, rewriteKind)[0]), followUpRewritten)
}

func TestFollowUp_AStandaloneAnswerAddsNoHint(t *testing.T) {
	h := followUpHarness(t)
	h.server.Push(genkitxtest.Turn{Text: standaloneMarker}, genkitxtest.Turn{Text: "6 ngày"})

	h.runAll(t, "nghỉ phép năm của nhân viên thử việc là mấy ngày")

	require.Len(t, fastRequests(h), 1)
	require.NotContains(t, lastUserMessage(t, h.server.Requests()[1]), followUpHintLabel)
	require.Equal(t, "success", stepOutcome(h, rewriteKind))
	require.JSONEq(t, `{"kind":"followup","standalone":true}`, string(stepDetails(h, rewriteKind)[0]))
}

func TestFollowUp_AFirstMessageMakesNoCall(t *testing.T) {
	h := newHarness(t, withFast, withFastRef, withFollowUp(true))
	h.server.Push(genkitxtest.Turn{Text: "12 ngày"}, genkitxtest.Turn{Text: "Nghỉ phép"})

	h.runAll(t, "nghỉ phép mấy ngày")

	require.Equal(t, defaultModelRef, requestModel(h.server.Requests()[0]), "the first request is the answer")
	require.NotContains(t, h.store.stepKinds(), rewriteKind)
}

func TestFollowUp_TheSwitchOffMakesNoCall(t *testing.T) {
	h := followUpHarness(t, withFollowUp(false))
	h.server.Push(genkitxtest.Turn{Text: "6 ngày"})

	h.runAll(t, followUpQuestion)

	require.Len(t, h.server.Requests(), 1)
	require.Empty(t, fastRequests(h))
	require.NotContains(t, lastUserMessage(t, h.server.Requests()[0]), followUpHintLabel)
	require.NotContains(t, h.store.stepKinds(), rewriteKind)
}

func TestFollowUp_AFastModelErrorNeverFailsTheRun(t *testing.T) {
	h := followUpHarness(t)
	h.server.Push(genkitxtest.Turn{Status: 400}, genkitxtest.Turn{Text: "6 ngày"})

	events := h.runAll(t, followUpQuestion)

	require.Equal(t, "error", stepOutcome(h, rewriteKind))
	require.NotContains(t, lastUserMessage(t, h.server.Requests()[len(h.server.Requests())-1]), followUpHintLabel, "messages unchanged on a fast-model error")
	require.Equal(t, "6 ngày", answerText(events))
	require.IsType(t, model.Finish{}, events[len(events)-1])
	require.Equal(t, convmodel.RunStatusCompleted, h.store.finished[0].Status)
}

func TestFollowUp_AnEmptyOrOverlongReplyIsSkipped(t *testing.T) {
	for name, reply := range map[string]string{"empty": "   ", "overlong": strings.Repeat("a", 501)} {
		t.Run(name, func(t *testing.T) {
			h := followUpHarness(t)
			h.server.Push(genkitxtest.Turn{Text: reply}, genkitxtest.Turn{Text: "6 ngày"})

			h.runAll(t, followUpQuestion)

			require.Equal(t, "skipped", stepOutcome(h, rewriteKind))
			require.NotContains(t, lastUserMessage(t, h.server.Requests()[1]), followUpHintLabel)
		})
	}
}

func TestFollowUp_IsLedgeredWithTheStepItRecords(t *testing.T) {
	h := followUpHarness(t, withFakeLedger(t, nil))
	h.server.Push(genkitxtest.Turn{Text: followUpRewritten}, genkitxtest.Turn{Text: "6 ngày"})

	h.runAll(t, followUpQuestion)

	rows := h.ledger.callsOfRole(llmmodel.RoleChatFast)
	require.Len(t, rows, 1)
	require.Equal(t, h.stepsOfKind(rewriteKind)[0], rows[0].Step, "the ledger row and the run_steps row share the step number")
}

func TestFollowUp_ADiacriticFreeQuestionStillRewrites(t *testing.T) {
	h := followUpHarness(t)
	h.server.Push(genkitxtest.Turn{Text: "Nhân viên thử việc nghỉ phép mấy ngày?"}, genkitxtest.Turn{Text: "6 ngày"})

	h.runAll(t, "con thu viec thi sao")

	asked := lastUserMessage(t, h.server.Requests()[1])
	require.True(t, strings.HasPrefix(asked, "con thu viec thi sao"))
	require.Contains(t, asked, followUpHintLabel)
}

func TestFollowUp_TheFastPathNeverRewrites(t *testing.T) {
	decisions := genkitxtest.NewDecisionsServer(t, routeAnswer("smalltalk", 0.95))
	h := followUpHarness(t, withRouter(decisions), withFastRef)
	h.server.Push(genkitxtest.Turn{Text: "Chào bạn!"})

	h.runAll(t, "cảm ơn nhé")

	require.Len(t, h.server.Requests(), 1, "chat.fast answers once and no rewrite call precedes it")
	require.NotContains(t, h.store.stepKinds(), rewriteKind)
}

func TestFollowUp_ASteerAndTheToolLoopDoNotRepeatTheRewrite(t *testing.T) {
	h := followUpHarness(t)
	h.control.queueSteer(true, "chỉ cần bảng giá")
	h.server.Push(
		genkitxtest.Turn{Text: standaloneMarker},
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "giá")}},
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_2", "giá thử việc")}},
		genkitxtest.Turn{Text: "Bảng giá [1]."},
	)
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) {
		return searchData(false, chunkSpec{"c-1", 1, "Pro 500k"}), nil
	}

	events := h.runAll(t, followUpQuestion)

	require.Len(t, fastRequests(h), 1, "once in answer(), not per loop step and not for the steer text")
	require.Len(t, h.stepsOfKind(rewriteKind), 1)
	require.Equal(t, "Bảng giá [1].", answerText(events))
}

// The worker cannot tell a regenerate from a submit: the run row names no trigger, and both replay the stored question
// over the earlier turns. A regenerated follow-up is therefore rewritten like the first time (same hint, in memory),
// and it completes.
func TestFollowUp_ARegeneratedQuestionRunsLikeASubmit(t *testing.T) {
	h := followUpHarness(t)
	h.seed(followUpQuestion) // BeginRun left the stored question as the last message; its old answer was dropped
	h.server.Push(genkitxtest.Turn{Text: followUpRewritten}, genkitxtest.Turn{Text: "6 ngày"})

	terminal, err := h.service(t).Execute(tenant.WithID(context.Background(), testOrgID), h.input())

	require.NoError(t, err)
	require.IsType(t, model.Finish{}, terminal)
	require.Len(t, fastRequests(h), 1)
	require.NotContains(t, toJSON(t, h.store.messages), followUpHintLabel)
}
