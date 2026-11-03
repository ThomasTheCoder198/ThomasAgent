package client_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

// renewerFake records the OAuth servers a run asked to renew the token of.
type renewerFake struct {
	mu    sync.Mutex
	asked []uuid.UUID
	err   error
}

func (r *renewerFake) RenewAccessToken(_ context.Context, server mcpmodel.Server) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, server.ID)
	return r.err
}

// connectScript answers the nth connect with errs[n] (nil = a working session); past the script every connect works.
type connectScript struct {
	mu      sync.Mutex
	errs    []error
	dials   int
	callErr error
}

func (c *connectScript) Connect(context.Context, mcpx.Endpoint) (mcpx.Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := c.dials
	c.dials++
	if n < len(c.errs) && c.errs[n] != nil {
		return nil, c.errs[n]
	}
	return &callSession{result: mcpx.CallResult{ModelText: "ok", UIOutput: json.RawMessage(`{}`)}, err: c.callErr}, nil
}

type renewFixture struct {
	caller  *mcpclient.RunCaller
	script  *connectScript
	renewer *renewerFake
	marker  *recordedMarker
	tool    appmodel.OfferedExternalTool
}

func newRenewFixture(script *connectScript, renewer *renewerFake, kind mcpmodel.AuthKind) renewFixture {
	server := mcpmodel.Server{ID: uuid.New(), Slug: "sample", URL: "https://mcp.example.com/mcp", Transport: mcpx.TransportStreamableHTTP, AuthKind: kind}
	marker := &recordedMarker{}
	factory := mcpclient.NewRunCallerFactory(script, &fakeServers{servers: map[uuid.UUID]mcpmodel.Server{server.ID: server}}, &fakeHeaders{}, marker,
		outputCap, &recordedToolLog{}, slog.New(slog.NewJSONHandler(io.Discard, nil)), mcpclient.WithOAuthRenewal(renewer))
	return renewFixture{caller: factory.NewRunCaller(context.Background()), script: script, renewer: renewer, marker: marker,
		tool: appmodel.OfferedExternalTool{ServerID: server.ID, ServerSlug: "sample", Name: "get_time"}}
}

func TestRunCaller_A401OnConnectRenewsTheTokenAndReconnectsOnce(t *testing.T) {
	f := newRenewFixture(&connectScript{errs: []error{errors.ErrMCPAuthRequired}}, &renewerFake{}, mcpmodel.AuthOAuth)
	result, err := f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Equal(t, "ok", result.ModelText)
	require.Len(t, f.renewer.asked, 1)
	require.Equal(t, 2, f.script.dials)
	require.Empty(t, f.marker.recorded(), "the run recovered: the server's health is not written")
}

func TestRunCaller_ASecond401IsAuthRequiredAndMarksTheServerOnce(t *testing.T) {
	f := newRenewFixture(&connectScript{errs: []error{errors.ErrMCPAuthRequired, errors.ErrMCPAuthRequired, errors.ErrMCPAuthRequired}}, &renewerFake{}, mcpmodel.AuthOAuth)
	_, err := f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	require.Len(t, f.renewer.asked, 1, "one renewal, never a loop")
	require.Equal(t, 2, f.script.dials)
	require.Equal(t, []mark{{f.tool.ServerID, string(errors.CodeMCPAuthRequired)}}, f.marker.recorded())

	_, err = f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	require.Equal(t, 2, f.script.dials, "the dropped server is not dialled again in this run")
}

func TestRunCaller_AFailedRenewalIsAuthRequiredWithoutAReconnect(t *testing.T) {
	f := newRenewFixture(&connectScript{errs: []error{errors.ErrMCPAuthRequired}}, &renewerFake{err: errors.ErrMCPAuthRequired}, mcpmodel.AuthOAuth)
	_, err := f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	require.Equal(t, 1, f.script.dials)
}

func TestRunCaller_A401OnAToolCallIsNeverRetried(t *testing.T) {
	script := &connectScript{callErr: errors.ErrMCPAuthRequired}
	f := newRenewFixture(script, &renewerFake{}, mcpmodel.AuthOAuth)
	_, err := f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	require.Empty(t, f.renewer.asked, "a call may have had side effects: no renewal, no second call")
	require.Equal(t, 1, script.dials)
}

func TestRunCaller_A401OnAHeaderServerDoesNotTouchOAuth(t *testing.T) {
	f := newRenewFixture(&connectScript{errs: []error{errors.ErrMCPAuthRequired}}, &renewerFake{}, mcpmodel.AuthHeader)
	_, err := f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPAuthRequired)
	require.Empty(t, f.renewer.asked)
	require.Equal(t, 1, f.script.dials)
}

func TestRunCaller_AnUnavailableConnectOnAnOAuthServerIsNotRenewed(t *testing.T) {
	f := newRenewFixture(&connectScript{errs: []error{errors.ErrMCPUnavailable}}, &renewerFake{}, mcpmodel.AuthOAuth)
	_, err := f.caller.Call(t.Context(), f.tool, json.RawMessage(`{}`))
	require.ErrorIs(t, err, errors.ErrMCPUnavailable)
	require.Empty(t, f.renewer.asked)
}
