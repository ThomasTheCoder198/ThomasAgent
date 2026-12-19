package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

// Run 28fafaa8 cited [5] and [6] for the blocks labelled [11.5] and [11.6]: the model kept the block index and dropped
// the source number. The numbers it was given were right, so the rule has to say that a marker is the source number
// and that a block is cited by its whole label.
func TestPrompt_CitationRuleForbidsABareBlockIndex(t *testing.T) {
	r := cacheTestRun(cacheTestAgent(), convmodel.History{})

	sys := r.baseSystemPrompt()

	for _, phrase := range []string{"số nguồn", "chép nguyên nhãn", "[11.5]", "không bao giờ viết [5]", "Không đánh số"} {
		require.Contains(t, sys, phrase)
	}
}

func TestPrompt_CitationRuleIsOnTheFullRouteOnly(t *testing.T) {
	full := cacheTestRun(cacheTestAgent(), convmodel.History{})
	fast := cacheTestRun(cacheTestAgent(), convmodel.History{})
	fast.noTools = true

	require.Contains(t, full.baseSystemPrompt(), citationLabelRule)
	require.NotContains(t, fast.baseSystemPrompt(), citationLabelRule, "the fast route has no tools, so no sources to cite")
}
