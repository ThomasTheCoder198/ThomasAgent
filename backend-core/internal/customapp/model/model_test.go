package model_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

var providerToolName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func TestModelToolName_FitsProviderLimitAndParsesBack(t *testing.T) {
	name := appmodel.ModelToolName("abcdefghijklmnopqrst", "a2345678901234567890123456789012")
	require.Len(t, name, 57)
	require.Regexp(t, providerToolName, name)
	slug, tool, ok := appmodel.ParseModelToolName(name)
	require.True(t, ok)
	require.Equal(t, "abcdefghijklmnopqrst", slug)
	require.Equal(t, "a2345678901234567890123456789012", tool)
	_, _, ok = appmodel.ParseModelToolName("kb_search")
	require.False(t, ok)
}

func TestDefaultPolicy(t *testing.T) {
	require.Equal(t, appmodel.PolicyAuto, appmodel.DefaultPolicy(appmodel.ToolDef{ReadOnly: true}))
	require.Equal(t, appmodel.PolicyAsk, appmodel.DefaultPolicy(appmodel.ToolDef{}))
}

func TestFingerprint_ChangesWithDefinitionOnly(t *testing.T) {
	a := appmodel.ToolDef{Name: "t", Description: "d", Route: "/t", InputSchema: map[string]any{"type": "object"}, TimeoutMS: 1000}
	b := a
	fa, err := appmodel.Fingerprint(a)
	require.NoError(t, err)
	fb, _ := appmodel.Fingerprint(b)
	require.Equal(t, fa, fb)
	b.ReadOnly = true
	fc, _ := appmodel.Fingerprint(b)
	require.NotEqual(t, fa, fc)
}
