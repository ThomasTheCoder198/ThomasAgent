package model

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// The eval judge is only a ledger label: no capability set means the registry can never assign it to a model.
func TestRoleEvalJudge_IsALedgerLabelNeverAssignable(t *testing.T) {
	require.Equal(t, Role("eval_judge"), RoleEvalJudge)
	require.Nil(t, RequirementsForRole(RoleEvalJudge))
	require.False(t, slices.Contains(CoreChatRoles, RoleEvalJudge))
}

func TestCoreRoles_OnlyCoreRolesAreAssignable(t *testing.T) {
	require.Equal(t, []Role{RoleChatDefault, RoleChatFast, RoleVision, RoleDecision}, CoreChatRoles)
	for _, role := range []Role{"embedding", "rerank", "unknown"} {
		t.Run(string(role), func(t *testing.T) { require.Nil(t, RequirementsForRole(role)) })
	}
}

func TestCoreRoles_VisionRequiresVisionCapability(t *testing.T) {
	require.Equal(t, [][]Capability{{CapabilityVision}}, RequirementsForRole(RoleVision))
}
