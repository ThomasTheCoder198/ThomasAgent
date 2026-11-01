package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/client"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
)

const headerValue = "marker-secret-value-1234"

type fakeSession struct {
	tools  []mcpx.Tool
	err    error
	closed bool
}

func (s *fakeSession) ListTools(context.Context) ([]mcpx.Tool, error) { return s.tools, s.err }
func (s *fakeSession) CallTool(context.Context, string, json.RawMessage, ...mcpx.CallOption) (mcpx.CallResult, error) {
	return mcpx.CallResult{}, nil
}
func (s *fakeSession) Close() error { s.closed = true; return nil }

type fakeDialer struct {
	session  *fakeSession
	err      error
	endpoint mcpx.Endpoint
}

func (d *fakeDialer) Connect(_ context.Context, ep mcpx.Endpoint) (mcpx.Session, error) {
	d.endpoint = ep
	if d.err != nil {
		return nil, d.err
	}
	return d.session, nil
}

type fakeHeaders struct{ asked []mcpmodel.Server }

func (h *fakeHeaders) HeadersFor(_ context.Context, server mcpmodel.Server) (http.Header, error) {
	h.asked = append(h.asked, server)
	return http.Header{"X-Api-Key": {headerValue}}, nil
}

var notes = mcpmodel.Server{Slug: "notes", URL: "https://mcp.example.com/private/path?token=urlsecret", Transport: mcpx.TransportSSE}

func newClient(d *fakeDialer, h *fakeHeaders, logs *bytes.Buffer) *mcpclient.MCPToolClient {
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	return mcpclient.NewMCPToolClient(d, h, time.Second, logger)
}

func TestListTools_DialsWithTheServerAuthAndClosesTheSession(t *testing.T) {
	session := &fakeSession{tools: []mcpx.Tool{{Name: "a"}, {Name: "b"}}}
	dialer, headers := &fakeDialer{session: session}, &fakeHeaders{}
	var logs bytes.Buffer

	tools, err := newClient(dialer, headers, &logs).ListTools(context.Background(), notes)
	require.NoError(t, err)
	require.Len(t, tools, 2)
	require.True(t, session.closed)
	require.Equal(t, notes.URL, dialer.endpoint.URL)
	require.Equal(t, mcpx.TransportSSE, dialer.endpoint.Transport)

	got, err := dialer.endpoint.Headers(context.Background())
	require.NoError(t, err)
	require.Equal(t, http.Header{"X-Api-Key": {headerValue}}, got)
	require.Equal(t, "notes", headers.asked[0].Slug, "the header is read per request through the registry")
}

func TestListTools_LogsTheBoundaryWithoutSecretsOrPaths(t *testing.T) {
	dialer, headers := &fakeDialer{session: &fakeSession{tools: []mcpx.Tool{{Name: "a"}}}}, &fakeHeaders{}
	var logs bytes.Buffer
	client := newClient(dialer, headers, &logs)
	_, err := client.ListTools(context.Background(), notes)
	require.NoError(t, err)
	_, _ = dialer.endpoint.Headers(context.Background())

	var line map[string]any
	require.NoError(t, json.Unmarshal(logs.Bytes(), &line))
	require.Equal(t, "mcp call", line["msg"])
	require.Equal(t, "notes", line["server"])
	require.Equal(t, "ok", line["status"])
	require.Equal(t, float64(1), line["tool_count"])
	require.Contains(t, line, "duration_ms")
	require.NotContains(t, logs.String(), headerValue)
	require.NotContains(t, logs.String(), "private/path")
	require.NotContains(t, logs.String(), "urlsecret")
}

func TestListTools_FailureIsLoggedOnceWithItsCodeAndReturned(t *testing.T) {
	for name, dialer := range map[string]*fakeDialer{
		"connect": {err: errors.ErrMCPUnavailable},
		"list":    {session: &fakeSession{err: errors.ErrMCPAuthRequired}},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			_, err := newClient(dialer, &fakeHeaders{}, &logs).ListTools(context.Background(), notes)
			require.Error(t, err)
			require.Equal(t, 1, bytes.Count(logs.Bytes(), []byte("\n")))
			var line map[string]any
			require.NoError(t, json.Unmarshal(logs.Bytes(), &line))
			require.Equal(t, "WARN", line["level"])
			require.Equal(t, string(errors.CodeOf(err)), line["error_code"])
			if dialer.session != nil {
				require.True(t, dialer.session.closed, "a failed list still closes the session")
			}
		})
	}
}
