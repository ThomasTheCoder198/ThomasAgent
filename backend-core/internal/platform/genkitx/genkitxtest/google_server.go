package genkitxtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const googleStreamSuffix = ":streamGenerateContent"

// NewGoogleServer scripts Gemini generateContent answers (JSON and SSE) at {URL}/v1beta/models/{model}:...
// Turn.Text and Turn.ToolCalls map to text and functionCall parts, Turn.InputTokens/OutputTokens to usageMetadata.
func NewGoogleServer(t testing.TB, turns ...Turn) *OpenAIServer {
	t.Helper()
	s := &OpenAIServer{turns: turns, wire: writeGoogle}
	server := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

func googleResponse(turn Turn, text string) map[string]any {
	parts := []map[string]any{}
	if text != "" {
		parts = append(parts, map[string]any{"text": text})
	}
	for _, call := range turn.ToolCalls {
		args := map[string]any{}
		_ = json.Unmarshal([]byte(call.Arguments), &args)
		parts = append(parts, map[string]any{"functionCall": map[string]any{"name": call.Name, "args": args}})
	}
	return map[string]any{
		"candidates": []any{map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "finishReason": "STOP", "index": 0}},
		"usageMetadata": map[string]any{
			"promptTokenCount": turn.InputTokens, "candidatesTokenCount": turn.OutputTokens,
			"totalTokenCount": turn.InputTokens + turn.OutputTokens,
		},
	}
}

func writeGoogle(w http.ResponseWriter, r *http.Request, _ map[string]any, turn Turn) {
	if !strings.Contains(r.URL.Path, googleStreamSuffix) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(googleResponse(turn, turn.Text))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	flusher, _ := w.(http.Flusher)
	for _, word := range strings.SplitAfter(turn.Text, " ") {
		if word == "" {
			continue
		}
		raw, _ := json.Marshal(googleResponse(Turn{}, word))
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	raw, _ := json.Marshal(googleResponse(Turn{ToolCalls: turn.ToolCalls, InputTokens: turn.InputTokens, OutputTokens: turn.OutputTokens}, ""))
	_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
}
