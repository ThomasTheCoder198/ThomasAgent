package genkitxtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	anthropicMessagesPath = "/v1/messages"
	stopEndTurn           = "end_turn"
	stopToolUse           = "tool_use"
	anthropicMessageType  = "message"
)

// NewAnthropicServer scripts Anthropic Messages answers (JSON and SSE) at {URL}/v1/messages. Turn.Text and
// Turn.ToolCalls map to text and tool_use blocks, Turn.InputTokens/OutputTokens to usage.
func NewAnthropicServer(t testing.TB, turns ...Turn) *OpenAIServer {
	t.Helper()
	s := &OpenAIServer{turns: turns, wire: writeAnthropic}
	server := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

func anthropicBlocks(turn Turn) []map[string]any {
	blocks := []map[string]any{}
	if turn.Text != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": turn.Text})
	}
	for _, call := range turn.ToolCalls {
		input := map[string]any{}
		_ = json.Unmarshal([]byte(call.Arguments), &input)
		blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": call.Name, "input": input})
	}
	return blocks
}

func anthropicStop(turn Turn) string {
	if len(turn.ToolCalls) > 0 {
		return stopToolUse
	}
	return stopEndTurn
}

func writeAnthropic(w http.ResponseWriter, _ *http.Request, body map[string]any, turn Turn) {
	model, _ := body["model"].(string)
	usage := map[string]any{"input_tokens": turn.InputTokens, "output_tokens": turn.OutputTokens}
	if turn.CachedTokens > 0 {
		usage["cache_read_input_tokens"] = turn.CachedTokens
	}
	if stream, _ := body["stream"].(bool); !stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": fixtureID, "type": anthropicMessageType, "role": "assistant", "model": model,
			"content": anthropicBlocks(turn), "stop_reason": anthropicStop(turn), "usage": usage,
		})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	flusher, _ := w.(http.Flusher)
	send := func(event string, v any) {
		raw, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	start := map[string]any{"id": fixtureID, "type": anthropicMessageType, "role": "assistant", "model": model, "content": []any{},
		"stop_reason": nil, "usage": map[string]any{"input_tokens": turn.InputTokens, "output_tokens": 1}}
	send("message_start", map[string]any{"type": "message_start", "message": start})
	for index, block := range anthropicBlocks(turn) {
		if block["type"] == "text" {
			send("content_block_start", map[string]any{"type": "content_block_start", "index": index, "content_block": map[string]any{"type": "text", "text": ""}})
			for _, word := range strings.SplitAfter(turn.Text, " ") {
				if word != "" {
					send("content_block_delta", map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "text_delta", "text": word}})
				}
			}
		} else {
			send("content_block_start", map[string]any{"type": "content_block_start", "index": index,
				"content_block": map[string]any{"type": "tool_use", "id": block["id"], "name": block["name"], "input": map[string]any{}}})
			arguments, _ := json.Marshal(block["input"])
			send("content_block_delta", map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(arguments)}})
		}
		send("content_block_stop", map[string]any{"type": "content_block_stop", "index": index})
	}
	send("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": anthropicStop(turn)}, "usage": map[string]any{"output_tokens": turn.OutputTokens}})
	send("message_stop", map[string]any{"type": "message_stop"})
}
