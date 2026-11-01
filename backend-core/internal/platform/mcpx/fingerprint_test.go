package mcpx

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFingerprint(t *testing.T) {
	tool := Tool{Name: "read", Description: "original", InputSchema: json.RawMessage(`{"type":"object","properties":{"b":{},"a":{}}}`)}
	first, err := Fingerprint(tool)
	require.NoError(t, err)
	require.Len(t, first, 64)
	reordered := tool
	reordered.InputSchema = json.RawMessage(`{ "properties":{"a":{},"b":{}}, "type":"object" }`)
	same, err := Fingerprint(reordered)
	require.NoError(t, err)
	require.Equal(t, first, same)
	for _, change := range []func(*Tool){func(v *Tool) { v.Description = "changed" }, func(v *Tool) { v.InputSchema = json.RawMessage(`{"type":"object"}`) }, func(v *Tool) { b := true; v.Annotations = &ToolAnnotations{ReadOnlyHint: &b} }} {
		changed := tool
		change(&changed)
		hash, err := Fingerprint(changed)
		require.NoError(t, err)
		require.NotEqual(t, first, hash)
	}
	tool.InputSchema = json.RawMessage(`invalid`)
	_, err = Fingerprint(tool)
	require.Error(t, err)
}
