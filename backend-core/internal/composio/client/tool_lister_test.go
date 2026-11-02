package client_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

type fakeSession struct {
	tools  []mcpx.Tool
	err    error
	closed int
}

func (s *fakeSession) ListTools(context.Context) ([]mcpx.Tool, error) { return s.tools, s.err }
func (s *fakeSession) CallTool(context.Context, string, json.RawMessage, ...mcpx.CallOption) (mcpx.CallResult, error) {
	return mcpx.CallResult{}, nil
}
func (s *fakeSession) Close() error { s.closed++; return nil }

type fakeDialer struct {
	session  *fakeSession
	err      error
	endpoint mcpx.Endpoint
}

func (d *fakeDialer) Connect(_ context.Context, endpoint mcpx.Endpoint) (mcpx.Session, error) {
	d.endpoint = endpoint
	if d.err != nil {
		return nil, d.err
	}
	return d.session, nil
}

func TestToolLister_ListsAndClosesTheSession(t *testing.T) {
	session := &fakeSession{tools: []mcpx.Tool{{Name: "COMPOSIO_SEARCH_TOOLS"}}}
	dialer := &fakeDialer{session: session}

	tools, err := composioclient.NewToolLister(dialer).ListTools(t.Context(), mcpx.Endpoint{URL: "https://backend.composio.dev/x/mcp"})

	require.NoError(t, err)
	require.Equal(t, []mcpx.Tool{{Name: "COMPOSIO_SEARCH_TOOLS"}}, tools)
	require.Equal(t, 1, session.closed)
	require.Equal(t, "https://backend.composio.dev/x/mcp", dialer.endpoint.URL)
}

func TestToolLister_FailuresPassThroughAndStillClose(t *testing.T) {
	_, err := composioclient.NewToolLister(&fakeDialer{err: errors.ErrMCPAuthRequired}).ListTools(t.Context(), mcpx.Endpoint{})
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)

	session := &fakeSession{err: errors.ErrMCPUnavailable}
	_, err = composioclient.NewToolLister(&fakeDialer{session: session}).ListTools(t.Context(), mcpx.Endpoint{})
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	require.Equal(t, 1, session.closed)
}
