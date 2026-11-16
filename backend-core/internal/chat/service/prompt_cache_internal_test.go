package service

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/worker"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

// These tests pin the order that makes provider-side prefix caching work (M6 measure 8): everything that stays the
// same across the steps of a run comes first, the one block that changes between turns (the conversation summary)
// comes last, and nothing unique to a run or a request reaches the system message or the tool block.

const (
	cacheTestSummary = "Người dùng đã hỏi về chính sách nghỉ phép."
	// isoDatePattern matches any calendar date or timestamp prefix; the system message carries none (it would change
	// the prefix every day).
	isoDatePattern = `\d{4}-\d{2}-\d{2}`
	cacheTestReqID = "req_cache-pin-0001"
)

func cacheTestRun(agent agentmodel.Agent, history convmodel.History) *run {
	return &run{
		agent:   agent,
		history: history,
		in:      worker.ExecuteInput{Run: convmodel.Run{ID: uuid.New(), RequestID: cacheTestReqID}},
	}
}

func cacheTestAgent() agentmodel.Agent {
	return agentmodel.Agent{Name: "Hỗ trợ", KBName: "Chính sách", Instructions: "Trả lời ngắn gọn."}
}

// The system message is built as baseSystemPrompt() + summaryBlock() in modelStep; the summary is the only part that
// changes between turns, so it must be the tail: a cached prefix then covers the whole base prompt.
func TestPrompt_VolatileSummaryIsLastInTheSystemMessage(t *testing.T) {
	withSummary := convmodel.History{Conversation: convmodel.Conversation{Summary: cacheTestSummary}}
	for name, history := range map[string]convmodel.History{
		"a stored summary": withSummary,
		"a history gap": {
			Conversation: convmodel.Conversation{Summary: cacheTestSummary, SummaryThroughSeq: 2},
			Messages:     []convmodel.Message{{Seq: 9}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := cacheTestRun(cacheTestAgent(), history)
			base, block := r.baseSystemPrompt(), r.summaryBlock()
			sys := base + block

			require.True(t, strings.HasSuffix(sys, block), "the summary block closes the system message")
			require.Contains(t, block, cacheTestSummary)
			require.NotContains(t, base, strings.TrimSpace(summaryHeading), "no summary text before the block")
			require.NotContains(t, base, cacheTestSummary)
		})
	}
	t.Run("no summary means the system message is the base prompt alone", func(t *testing.T) {
		r := cacheTestRun(cacheTestAgent(), convmodel.History{})
		require.Empty(t, r.summaryBlock())
		require.NotContains(t, r.baseSystemPrompt(), strings.TrimSpace(summaryHeading))
	})
}

// Go randomises map iteration. The toolset is built from slices, so the tool block must come out in the declared KB order,
// with identical schemas, on every build; a map ever reaching the block would reorder it and miss the cache.
func TestTools_OrderIsDeterministicAcrossRuns(t *testing.T) {
	const freshToolsets = 100
	want := make([]string, len(kbToolSpecs))
	for i, tool := range kbToolSpecs {
		want[i] = string(tool.name)
	}
	first := toolBlock(t, newToolsetForTest(t))
	require.Equal(t, want, first.names, "the block follows the declared order")
	for range freshToolsets {
		got := toolBlock(t, newToolsetForTest(t))
		require.Equal(t, first.names, got.names)
		require.Equal(t, first.definitions, got.definitions, "descriptions and schemas are byte-identical")
	}
}

func TestPrompt_NoTimestampOrRequestIdLeaksIntoTheSystemMessage(t *testing.T) {
	for name, noTools := range map[string]bool{"full path": false, "fast path": true} {
		t.Run(name, func(t *testing.T) {
			r := cacheTestRun(cacheTestAgent(), convmodel.History{})
			r.noTools = noTools
			sys := r.baseSystemPrompt()

			require.NotRegexp(t, regexp.MustCompile(isoDatePattern), sys, "no date or timestamp")
			require.NotContains(t, sys, r.in.Run.ID.String(), "no run id")
			require.NotContains(t, sys, cacheTestReqID, "no request id")
			require.NotContains(t, sys, r.in.Run.ConversationID.String(), "no conversation id")
		})
	}
}

// A second run with other ids builds the same bytes: nothing run-specific is in the prefix.
func TestPrompt_BasePromptIsIdenticalForDifferentRuns(t *testing.T) {
	a := cacheTestRun(cacheTestAgent(), convmodel.History{})
	b := cacheTestRun(cacheTestAgent(), convmodel.History{})
	b.in.Run.ID, b.in.Run.RequestID = uuid.New(), "req_other"

	require.Equal(t, a.baseSystemPrompt(), b.baseSystemPrompt())
}

type toolBlockView struct {
	names       []string
	definitions []string
}

// newToolsetForTest is the KB-only toolset a run without App tools offers.
func newToolsetForTest(t *testing.T) Toolset {
	t.Helper()
	defs, err := KBToolDefs()
	require.NoError(t, err)
	set, _, err := BuildToolset(defs, nil, nil, model.ChannelApp, 40)
	require.NoError(t, err)
	return set
}

// toolBlock reads the toolset through a run, the way modelStep gets its tools (r.toolRefs()).
func toolBlock(t *testing.T, set Toolset) toolBlockView {
	t.Helper()
	r := &run{toolset: set}
	var view toolBlockView
	for _, ref := range r.toolRefs() {
		tool, ok := ref.(ai.Tool)
		require.True(t, ok, "every ref is a full tool with a definition")
		raw, err := json.Marshal(tool.Definition())
		require.NoError(t, err)
		view.names = append(view.names, ref.Name())
		view.definitions = append(view.definitions, string(raw))
	}
	return view
}

// The citation rule must say where the marker goes and show it: the bad habit (a marker as a bullet label, or in
// front of the full stop) is the model's, so the prompt carries the example (FB-3b).
func TestPrompt_CitationRuleStatesPlacementWithAnExample(t *testing.T) {
	prompt := cacheTestRun(cacheTestAgent(), convmodel.History{}).baseSystemPrompt()

	require.Contains(t, prompt, "CUỐI câu")
	require.Contains(t, prompt, "ngay sau dấu chấm câu")
	require.Contains(t, prompt, "[1][2]")
	require.Contains(t, prompt, "Ví dụ đúng")
	require.Contains(t, prompt, "Ví dụ sai")
	require.Contains(t, prompt, "kb_search", "the other rules stay")
}

// The MCP caller is outside the org like a widget visitor, so it gets its own rules block; the block comes after
// everything the app channel has, so the cached prefix of the base prompt stays the same.
func TestPrompt_MCPChannelAddsOutsideCallerRules(t *testing.T) {
	app := cacheTestRun(cacheTestAgent(), convmodel.History{})
	mcp := cacheTestRun(cacheTestAgent(), convmodel.History{})
	mcp.channel = model.ChannelMCP

	appBase, mcpBase := app.baseSystemPrompt(), mcp.baseSystemPrompt()

	require.Contains(t, mcpBase, mcpHeading)
	require.NotContains(t, mcpBase, widgetHeading)
	before, _, found := strings.Cut(mcpBase, mcpHeading)
	require.True(t, found)
	require.Equal(t, appBase, before, "base prompt bytes before the block match the app channel")
	require.True(t, strings.HasSuffix(mcpBase, mcpPrompt), "the block closes the base prompt")
}
