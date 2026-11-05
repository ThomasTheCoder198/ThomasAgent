package model

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/uistream"
)

func TestFilterPart_AllEncoderAndStoredTypes(t *testing.T) {
	allowed := []string{"start", "finish", "text-start", "text-delta", "text-end", "text", "data-status", "source-document", "tool-input-start", "tool-input-available", "tool-output-available", "tool-output-error", "tool-output-denied", "dynamic-tool", "error"}
	dropped := []string{"reasoning-start", "reasoning-delta", "reasoning-end", "reasoning", "data-usage", "data-compaction", "data-citations", "data-citation-regenerated", "data-steer", "tool-approval-request", "tool-approval-response", "unknown"}
	for _, group := range []struct {
		types []string
		keep  bool
	}{{allowed, true}, {dropped, false}} {
		for _, kind := range group.types {
			t.Run(kind, func(t *testing.T) {
				part := uistream.Part{"type": kind, "text": "answer", "toolCallId": "call", "toolName": "Search", "state": "output-available", "input": "private", "output": "private", "errorText": "INTERNAL_ERROR", "requestId": "private", "messageMetadata": map[string]any{"runId": "run", "secret": "private"}}
				safe, ok := FilterPart(part, CitationSnippet)
				require.Equal(t, group.keep, ok)
				if ok {
					raw, err := json.Marshal(safe)
					require.NoError(t, err)
					require.NotContains(t, string(raw), "private")
					require.Equal(t, kind, safe["type"])
				}
				require.Equal(t, "private", part["input"])
			})
		}
	}
}

func TestFilterPart_SourceVisibilityAndTools(t *testing.T) {
	var source uistream.Part
	require.NoError(t, json.Unmarshal([]byte(`{"type":"source-document","sourceId":"1","providerMetadata":{"thomas":{"n":1,"title":"Guide","fileName":"g.txt","section":"A","pageStart":1,"pageEnd":2,"snippet":"excerpt","fileId":"file","blockIds":["block"],"chunkIds":["private"]}}}`), &source))
	for _, visibility := range []CitationVisibility{CitationSnippet, CitationViewer} {
		safe, ok := FilterPart(source, visibility)
		require.True(t, ok)
		raw, _ := json.Marshal(safe)
		require.Contains(t, string(raw), "excerpt")
		require.NotContains(t, string(raw), "chunkIds")
		if visibility == CitationViewer {
			require.Contains(t, string(raw), "fileId")
			require.Contains(t, string(raw), "blockIds")
		} else {
			require.NotContains(t, string(raw), "fileId")
			require.NotContains(t, string(raw), "blockIds")
		}
	}
	safe, ok := FilterPart(uistream.Part{"type": "dynamic-tool", "toolCallId": "call", "toolName": "Search", "state": "output-available", "input": "secret", "output": "secret"}, CitationSnippet)
	require.True(t, ok)
	require.Equal(t, uistream.Part{"type": "dynamic-tool", "toolCallId": "call", "toolName": "Search", "state": "output-available"}, safe)
	for _, state := range []string{"approval-requested", "approval-responded"} {
		_, ok := FilterPart(uistream.Part{"type": "dynamic-tool", "state": state}, CitationSnippet)
		require.False(t, ok)
	}
}
