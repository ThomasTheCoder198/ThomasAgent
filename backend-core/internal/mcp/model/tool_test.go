package model_test

import (
	stderrors "errors"
	"testing"

	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

func flag(v bool) *bool { return &v }

func TestDefaultPolicy_FollowsTheAnnotations(t *testing.T) {
	cases := map[string]struct {
		in   *mcpx.ToolAnnotations
		want appmodel.Policy
	}{
		"no annotations":         {nil, appmodel.PolicyAsk},
		"read only":              {&mcpx.ToolAnnotations{ReadOnlyHint: flag(true)}, appmodel.PolicyAuto},
		"destructive":            {&mcpx.ToolAnnotations{DestructiveHint: flag(true)}, appmodel.PolicyAsk},
		"read only and destruct": {&mcpx.ToolAnnotations{ReadOnlyHint: flag(true), DestructiveHint: flag(true)}, appmodel.PolicyAsk},
		"read only false":        {&mcpx.ToolAnnotations{ReadOnlyHint: flag(false)}, appmodel.PolicyAsk},
		"only idempotent":        {&mcpx.ToolAnnotations{IdempotentHint: flag(true)}, appmodel.PolicyAsk},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { require.Equal(t, c.want, mcpmodel.DefaultPolicy(c.in)) })
	}
}

func TestModelToolNames_AreStableAndNeverCollide(t *testing.T) {
	// "Get-Note" and "get_note" both sanitize to get_note; the sorted order decides who keeps the plain name.
	names := mcpmodel.ModelToolNames("notes", []string{"get_note", "Get-Note", "list"})
	require.Equal(t, "mcp_notes_list", names["list"])
	require.Len(t, map[string]bool{names["get_note"]: true, names["Get-Note"]: true}, 2)
	require.Equal(t, names, mcpmodel.ModelToolNames("notes", []string{"list", "Get-Note", "get_note"}), "input order does not matter")
}

func TestStatusForError_MapsTheCatalogCodes(t *testing.T) {
	status, code := mcpmodel.StatusForError(errors.ErrMCPAuthRequired)
	require.Equal(t, mcpmodel.StatusAuthRequired, status)
	require.Equal(t, string(errors.CodeMCPAuthRequired), code)

	status, _ = mcpmodel.StatusForError(errors.ErrMCPUnavailable.WithCause(stderrors.New("dial")))
	require.Equal(t, mcpmodel.StatusUnreachable, status)

	status, code = mcpmodel.StatusForError(errors.ErrMCPDestinationRejected)
	require.Equal(t, mcpmodel.StatusError, status)
	require.Equal(t, string(errors.CodeMCPDestinationRejected), code)

	status, code = mcpmodel.StatusForError(stderrors.New("boom"))
	require.Equal(t, mcpmodel.StatusError, status)
	require.Equal(t, string(errors.CodeInternalError), code)
}
