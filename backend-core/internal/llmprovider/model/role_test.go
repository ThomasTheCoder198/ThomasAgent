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
