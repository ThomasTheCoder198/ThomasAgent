package service

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
)

// The rule must reach the model on every channel and route: the leak seen in the app chat came from a rule that only
// the widget block carried, and the fast route has an instruction block of its own.
func TestPrompt_ConfidentialityRuleIsOnEveryChannelAndRoute(t *testing.T) {
	for _, channel := range []model.Channel{model.ChannelApp, model.ChannelWidget} {
		for name, noTools := range map[string]bool{"full path": false, "fast path": true} {
			t.Run(string(channel)+" "+name, func(t *testing.T) {
				r := cacheTestRun(cacheTestAgent(), convmodel.History{})
				r.channel, r.noTools = channel, noTools

				require.Contains(t, r.baseSystemPrompt(), confidentialityRule)
			})
		}
	}
}

// A rule that bans only verbatim quotes leaves paraphrase open, which is what leaked. Pin the three things it must forbid.
func TestPrompt_ConfidentialityRuleForbidsParaphraseAndConfirmation(t *testing.T) {
	for _, phrase := range []string{"trích", "tóm tắt", "diễn đạt lại", "xác nhận hay phủ nhận", "tên công cụ"} {
		require.Contains(t, confidentialityRule, phrase)
	}
}

// The rule comes from the platform, before anything an operator typed, so an Agent's own instructions cannot sit above it
// and override it by position.
func TestPrompt_ConfidentialityRulePrecedesTheAgentInstructions(t *testing.T) {
	r := cacheTestRun(cacheTestAgent(), convmodel.History{})
	sys := r.baseSystemPrompt()

	require.Less(t, strings.Index(sys, confidentialityRule), strings.Index(sys, r.agent.Instructions))
}
