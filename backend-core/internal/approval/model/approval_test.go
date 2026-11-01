package model_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/approval/model"
)

func TestNewApprovalID_IsPrefixedHexWithoutDashesAndUnique(t *testing.T) {
	first, second := model.NewApprovalID(), model.NewApprovalID()
	require.Regexp(t, `^appr_[0-9a-f]{32}$`, first)
	require.NotEqual(t, first, second)
}
