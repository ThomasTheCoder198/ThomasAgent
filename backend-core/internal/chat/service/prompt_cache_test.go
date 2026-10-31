package service_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// toolRounds is how many tool-calling model steps the run takes before it answers.
const toolRounds = 3

// Provider-side prefix caching only helps when the bytes ahead of the history do not move between the steps of a
// run: the system message and the tool block must be identical on every model step (M6 measure 8).
func TestPrompt_SystemPrefixIsIdenticalAcrossStepsOfOneRun(t *testing.T) {
	h := newHarness(t)
	var turns []genkitxtest.Turn
	for i := range toolRounds {
		turns = append(turns, genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_"+string(rune('a'+i)), "câu hỏi khác nhau "+string(rune('a'+i)))}})
	}
	h.tools.answer = func(int, ragx.ToolName, map[string]any) (json.RawMessage, error) { return searchData(false), nil }
	h.server.Push(append(turns, genkitxtest.Turn{Text: "ok"})...)

	h.runAll(t, "hoàn tiền thế nào?")

	// Only the answering model's requests carry tools; the title call (if any) does not.
	var steps []genkitxtest.Request
	for _, req := range h.server.Requests() {
		if _, ok := req.Body["tools"]; ok {
			steps = append(steps, req)
		}
	}
	require.GreaterOrEqual(t, len(steps), toolRounds+1, "every tool round and the final answer is one model step")
	firstSystem, firstRest := chatInput(steps[0])
	firstTools := toolsJSON(t, steps[0])
	require.NotEmpty(t, firstSystem)
	require.NotEmpty(t, firstTools)
	for i, req := range steps[1:] {
		system, rest := chatInput(req)
		require.Equal(t, firstSystem, system, "step %d: byte-identical system message", i+1)
		require.Equal(t, firstTools, toolsJSON(t, req), "step %d: the same tool block", i+1)
		require.NotEqual(t, firstRest, rest, "only the history after the prefix changes")
	}
}

func toolsJSON(t *testing.T, req genkitxtest.Request) string {
	t.Helper()
	raw, err := json.Marshal(req.Body["tools"])
	require.NoError(t, err)
	return string(raw)
}
