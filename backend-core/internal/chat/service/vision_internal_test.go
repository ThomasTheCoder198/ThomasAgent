package service

import (
	"testing"

	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

func TestNativeImages_PolicyMatrix(t *testing.T) {
	sees := llmmodel.ResolvedModel{Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools, llmmodel.CapabilityVision}}
	blind := llmmodel.ResolvedModel{Capabilities: []llmmodel.Capability{llmmodel.CapabilityChat, llmmodel.CapabilityTools}}
	for _, tc := range []struct {
		policy agentmodel.AttachmentPolicy
		model  llmmodel.ResolvedModel
		want   bool
	}{
		{agentmodel.AttachmentPolicyAuto, sees, true},
		{agentmodel.AttachmentPolicyNativeWhenSupported, sees, true},
		{agentmodel.AttachmentPolicyAlwaysExtract, sees, false},
		{agentmodel.AttachmentPolicyAuto, blind, false},
		{agentmodel.AttachmentPolicyNativeWhenSupported, blind, false},
		{agentmodel.AttachmentPolicyAlwaysExtract, blind, false},
		{"", sees, true}, // a stored Agent is never empty, but an unset policy reads as the default
	} {
		require.Equal(t, tc.want, nativeImages(tc.policy, tc.model), "%s / %v", tc.policy, tc.model.Capabilities)
	}
}
