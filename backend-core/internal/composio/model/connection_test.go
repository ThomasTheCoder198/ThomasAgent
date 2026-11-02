package model_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

func TestNormalizeToolkits(t *testing.T) {
	got, err := model.NormalizeToolkits([]string{"github", "gmail", "github"}, 10)
	require.NoError(t, err)
	require.Equal(t, []string{"github", "gmail"}, got)

	got, err = model.NormalizeToolkits([]string{}, 10)
	require.NoError(t, err)
	require.Empty(t, got)

	for name, in := range map[string][]string{
		"nil":        nil,
		"upper case": {"GitHub"},
		"dash":       {"git-hub"},
		"empty":      {""},
		"too long":   {strings.Repeat("a", 65)},
		"too many":   {"a", "b", "c"},
	} {
		_, err := model.NormalizeToolkits(in, 2)
		require.ErrorIs(t, err, errors.ErrValidationFailed, name)
	}
	_, err = model.NormalizeToolkits([]string{strings.Repeat("a", 64)}, 2)
	require.NoError(t, err)
}

func TestConnection_HasSession(t *testing.T) {
	c := model.Connection{Toolkits: []string{"github"}, SessionToolkits: []string{"github"}, SessionID: "s", MCPURL: "https://x/mcp"}
	require.True(t, c.HasSession())
	c.SessionToolkits = []string{"gmail"}
	require.False(t, c.HasSession(), "a toolkit change needs a new session")
	c.SessionToolkits = []string{"github"}
	c.SessionID = ""
	require.False(t, c.HasSession(), "an invalidated session needs a new one")
}

func TestUserID_IsDerivedFromTenant(t *testing.T) {
	require.Equal(t, "thomas-org-abc", model.UserID("abc"))
}

func TestDefaultPolicy_FollowsOD2(t *testing.T) {
	yes := true
	readOnly := &mcpx.ToolAnnotations{ReadOnlyHint: &yes}
	for name, want := range map[string]appmodel.Policy{
		model.ToolSearchTools: appmodel.PolicyAuto, model.ToolGetToolSchemas: appmodel.PolicyAuto,
		model.ToolManageConnection: appmodel.PolicyAuto, model.ToolMultiExecute: appmodel.PolicyAsk,
		model.ToolRemoteBash: appmodel.PolicyOff, model.ToolRemoteWorkbench: appmodel.PolicyOff,
	} {
		require.Equal(t, want, model.DefaultPolicy(name, readOnly), name)
	}
	require.Equal(t, appmodel.PolicyAuto, model.DefaultPolicy("COMPOSIO_NEW_READER", readOnly))
	require.Equal(t, appmodel.PolicyAsk, model.DefaultPolicy("COMPOSIO_NEW_WRITER", nil))
}
