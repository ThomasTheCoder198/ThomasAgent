package model_test

import (
	"encoding/base64"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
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

func TestToolCallCursor_RoundTripsAndRejectsGarbage(t *testing.T) {
	pos := appmodel.ToolCallPosition{At: time.Date(2026, 11, 1, 9, 30, 15, 123456000, time.FixedZone("x", 7*3600)), ID: uuid.New()}
	got, ok := appmodel.ParseToolCallCursor(pos.EncodeCursor())
	require.True(t, ok)
	require.True(t, pos.At.Equal(got.At), "the instant survives, whatever the zone")
	require.Equal(t, pos.ID, got.ID)

	for _, bad := range []string{"", "***", "bm8tc2VwYXJhdG9y", base64.RawURLEncoding.EncodeToString([]byte("not-a-time|" + uuid.NewString())), base64.RawURLEncoding.EncodeToString([]byte(time.Now().Format(time.RFC3339Nano) + "|not-a-uuid"))} {
		_, ok := appmodel.ParseToolCallCursor(bad)
		require.False(t, ok, bad)
	}
}
