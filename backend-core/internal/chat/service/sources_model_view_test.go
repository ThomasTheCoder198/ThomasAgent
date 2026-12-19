package service_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/genkitx/genkitxtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
)

// Run 28fafaa8 (flagged [4], [5], [6]): two parallel searches, then a read of a section the first search had returned.
// The numbers the model reads are right and unambiguous: a chunk keeps the number it first got, every block label
// carries its own result's number, and a result that repeats earlier chunks lists them in ragx's rank order, not in
// number order. Pinned so a future change cannot blame the numbering for a wrong marker without breaking this.
func TestSources_ModelReadsEveryLabelUnderItsOwnSourceNumber(t *testing.T) {
	h := newHarness(t)
	h.server.Push(
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{searchCall("call_1", "a"), searchCall("call_2", "b")}},
		genkitxtest.Turn{ToolCalls: []genkitxtest.ToolCall{{ID: "call_3", Name: "kb_read_section", Arguments: `{"nodeId":"9b2f0c1e-0000-4000-8000-000000000001"}`}}},
		genkitxtest.Turn{Text: "Xong."},
	)
	h.tools.answer = func(_ int, tool ragx.ToolName, input map[string]any) (json.RawMessage, error) {
		switch {
		case tool == ragx.ToolKBReadSection:
			return json.RawMessage(sectionReadData), nil
		case input["query"] == "a":
			return searchData(false, chunkSpec{"c-1", 1, "Một"}, chunkSpec{"c-9", 2, "Chín"}, chunkSpec{"c-3", 3, "Ba"}, chunkSpec{"c-2", 4, "Hai"}), nil
		default:
			return searchData(false, chunkSpec{"c-1", 1, "Một"}, chunkSpec{"c-2", 2, "Hai"}, chunkSpec{"c-3", 3, "Ba"}, chunkSpec{"c-4", 4, "Bốn"}), nil
		}
	}

	events := h.runAll(t, "a và b?")

	require.Len(t, eventsOf[model.SourceDocument](events), 6, "five distinct chunks and one section: each source is announced once")
	outputs := toolOutputs(t, h.server.Requests()[1])
	require.Len(t, outputs, 2)
	var sources [][]int
	for _, out := range outputs {
		var numbers []int
		for _, result := range out.Results {
			numbers = append(numbers, result.Source)
			for _, block := range result.Blocks {
				require.True(t, strings.HasPrefix(block.Label, fmt.Sprintf("[%d.", result.Source)), "a block label starts with its result's source number")
			}
		}
		sources = append(sources, numbers)
	}
	require.Equal(t, [][]int{{1, 2, 3, 4}, {1, 4, 3, 5}}, sources,
		"request order decides the numbers; a repeated chunk keeps its first number wherever ragx ranks it")
	text := h.toolResponseText(t, 2, "call_3")
	require.Contains(t, text, `"source":6`, "a read of a section a search already returned is a new source, labelled by its own number")
	require.Contains(t, text, `"label":"[6.2]"`)
}
