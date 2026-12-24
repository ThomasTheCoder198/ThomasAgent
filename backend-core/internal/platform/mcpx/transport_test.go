package mcpx

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

func TestTransportOriginAndRedirect(t *testing.T) {
	var reached atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer other.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	parsed, err := url.Parse(origin.URL)
	require.NoError(t, err)
	client := endpointClient(origin.Client(), parsed, nil, 100)
	for _, destination := range []string{other.URL, origin.URL} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, destination, nil)
		require.NoError(t, err)
		response, err := client.Do(req)
		if response != nil {
			_ = response.Body.Close()
		}
		require.ErrorIs(t, err, errors.ErrMCPDestinationRejected)
	}
	require.Zero(t, reached.Load())
	a, _ := url.Parse("https://EXAMPLE.com/mcp")
	b, _ := url.Parse("https://example.com:443/messages")
	require.True(t, sameOrigin(a, b))
	b.Scheme = "http"
	require.False(t, sameOrigin(a, b))
}

func TestTransportHeadersAndCap(t *testing.T) {
	var calls atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "rotated", r.Header.Get("X-Api-Key"))
		require.Empty(t, r.Header.Get(requestid.Header))
		w.Header().Set("Content-Type", "application/json")
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, "12345")
	}))
	defer ts.Close()
	origin, _ := url.Parse(ts.URL)
	client := endpointClient(ts.Client(), origin, func(context.Context) (http.Header, error) {
		calls.Add(1)
		return http.Header{"X-Api-Key": []string{"rotated"}, requestid.Header: []string{"private"}}, nil
	}, 4)
	for range 2 {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL, nil)
		require.NoError(t, err)
		res, err := client.Do(req)
		require.NoError(t, err)
		_, err = io.ReadAll(res.Body)
		require.ErrorIs(t, err, errors.ErrMCPResponseInvalid)
		require.NoError(t, res.Body.Close())
	}
	require.EqualValues(t, 2, calls.Load())
}

func TestListToolsPagination(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(string(rune('0'+limit)), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					ID     any    `json:"id"`
					Method string `json:"method"`
					Params struct {
						Cursor string `json:"cursor"`
					} `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				if request.ID == nil {
					w.WriteHeader(http.StatusAccepted)
					return
				}
				var result any
				switch request.Method {
				case "initialize":
					result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "pages", "version": "1"}}
				case "tools/list":
					if request.Params.Cursor == "" {
						result = map[string]any{"tools": []any{map[string]any{"name": "one", "inputSchema": map[string]any{"type": "object"}}}, "nextCursor": "second"}
					} else {
						result = map[string]any{"tools": []any{map[string]any{"name": "two", "inputSchema": map[string]any{"type": "object"}}}}
					}
				default:
					t.Errorf("unexpected method: %s", request.Method)
				}
				w.Header().Set("Content-Type", "application/json")
				require.NoError(t, json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}))
			}))
			defer ts.Close()
			cfg := testConfig()
			cfg.ListMaxPages = limit
			s, err := NewDialer(ts.Client(), cfg).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
			require.NoError(t, err)
			defer s.Close()
			tools, err := s.ListTools(t.Context())
			if limit == 1 {
				require.ErrorIs(t, err, errors.ErrMCPResponseInvalid)
				var app *errors.AppError
				require.ErrorAs(t, err, &app)
				require.Equal(t, "too_many_pages", app.Details["reason"])
			} else {
				require.NoError(t, err)
				require.Len(t, tools, 2)
			}
		})
	}
}

func TestSSECrossOriginEndpoint(t *testing.T) {
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer target.Close()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: endpoint\ndata: "+target.URL+"/messages\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer ts.Close()
	_, err := NewDialer(ts.Client(), testConfig()).Connect(t.Context(), testEndpoint(ts.URL, TransportSSE))
	require.ErrorIs(t, err, errors.ErrMCPDestinationRejected)
	require.Zero(t, reached.Load())
}

func TestCappedBodyExactLimit(t *testing.T) {
	b := &cappedBody{ReadCloser: io.NopCloser(strings.NewReader("1234")), remaining: 4}
	data, err := io.ReadAll(b)
	require.NoError(t, err)
	require.Equal(t, "1234", string(data))
	require.NoError(t, b.Close())
}
