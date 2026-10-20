package service_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
)

const (
	titleQuestion = "Cho hỏi chính sách hoàn tiền thế nào?"
	agentFastKey  = "sk-agent-fast"
)

// withAgentFastPin pins the Agent's chat.fast to its own model (with its own key) and leaves the org role unassigned.
func withAgentFastPin(h *harness) {
	pinned := fixtureModel(h.server, llmmodel.CapabilityChat)
	pinned.APIKey, pinned.KeyVersion, pinned.ModelRef = agentFastKey, "v2", "test/agent-fast"
	pinID := uuid.New()
	agents := h.deps.Agents.(fakeAgents)
	agents.agent.ModelOverrides = map[llmmodel.Role]uuid.UUID{llmmodel.RoleChatFast: pinID}
	h.deps.Agents = agents
	models := h.deps.Models.(fakeModels)
	models.byID = map[uuid.UUID]llmmodel.ResolvedModel{pinID: pinned}
	h.deps.Models = models
}

// Index amendment 12: an Agent's chat.fast pin names the conversation, even with no org chat.fast.
func TestTitle_AgentFastPinIsUsed(t *testing.T) {
	h := newHarness(t, withAgentFastPin)
	h.server.Push(genkitxtest.Turn{Text: "ok"}, genkitxtest.Turn{Text: "Chính sách hoàn tiền"})

	h.runAll(t, titleQuestion)

	require.Equal(t, "Chính sách hoàn tiền", h.store.title)
	requests := h.server.Requests()
	require.Len(t, requests, 2)
	require.Equal(t, "Bearer "+agentFastKey, requests[1].Header.Get("Authorization"), "the title call uses the pinned model")
}

// R13.
func TestTitle_FastModelNamesANewConversation(t *testing.T) {
	h := newHarness(t, withFast)
	h.server.Push(genkitxtest.Turn{Text: "Trong 7 ngày."}, genkitxtest.Turn{Text: "\"Chính sách hoàn tiền\"\n"})

	h.runAll(t, titleQuestion)

	require.Equal(t, "Chính sách hoàn tiền", h.store.title)
	require.Equal(t, "success", stepOutcome(h, "title"))
	require.Contains(t, lastUserText(t, h.server.Requests()[1]), titleQuestion)
}

// R13 failure rule and B2-13: no chat.fast → the first CORE_CHAT_TITLE_MAX_RUNES runes of the question.
func TestTitle_WithoutFastModelUsesTheQuestion(t *testing.T) {
	h := newHarness(t)
	question := "Xin cho biết " + strings.Repeat("ầ", 70)
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	h.runAll(t, question)

	require.Equal(t, string([]rune(question)[:60]), h.store.title)
	require.Len(t, h.server.Requests(), 1, "no title call without chat.fast")
	require.NotContains(t, h.store.stepKinds(), "title")
}

func TestTitle_FailureUsesTheQuestion(t *testing.T) {
	h := newHarness(t, withFast)
	h.server.Push(genkitxtest.Turn{Text: "ok"}, genkitxtest.Turn{Status: 500})

	h.runAll(t, titleQuestion)

	require.Equal(t, titleQuestion, h.store.title)
	require.Equal(t, "error", stepOutcome(h, "title"))
}

func TestTitle_ExistingTitleIsKept(t *testing.T) {
	h := newHarness(t, withFast)
	seedConversation(h, existingTitle, 1, 0)
	h.server.Push(genkitxtest.Turn{Text: "ok"})

	h.runAll(t, "câu 2")

	require.Empty(t, h.store.title, "SetTitle is never called")
	require.Len(t, h.server.Requests(), 1)
}
