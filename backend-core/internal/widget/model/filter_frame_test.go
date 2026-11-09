package model

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	frameGoldenDir = "../../chat/uistream/testdata/"
	dataPrefix     = "data: "
)

// filterGolden applies the live filter to every frame of a recorded stream, as the public route does.
func filterGolden(t *testing.T, name string, visibility CitationVisibility) string {
	t.Helper()
	raw, err := os.ReadFile(frameGoldenDir + name)
	require.NoError(t, err)
	var out []string
	for _, block := range strings.Split(strings.TrimSpace(string(raw)), "\n\n") {
		frame := strings.TrimPrefix(block, dataPrefix)
		if safe, ok := FilterFrame([]byte(frame), visibility); ok {
			out = append(out, dataPrefix+string(safe))
		}
	}
	return strings.Join(out, "\n\n") + "\n"
}

func TestFilterFrame_RecordedRunMatchesTheWidgetGolden(t *testing.T) {
	want, err := os.ReadFile(frameGoldenDir + "kb-run.widget.sse")
	require.NoError(t, err)
	require.Equal(t, string(want), filterGolden(t, "kb-run.sse", CitationSnippet))
}

func TestFilterFrame_DoneAndNonJSONFramesAreDropped(t *testing.T) {
	_, ok := FilterFrame([]byte("[DONE]"), CitationSnippet)
	require.False(t, ok)
	_, ok = FilterFrame([]byte("not json"), CitationSnippet)
	require.False(t, ok)
}
