package mcpx

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// A 404 or 410 answers a session the server no longer knows (a Composio Tool Router session id sits in the URL path):
// the caller may open a new one. It is still MCP_UNAVAILABLE for everyone else; any other 4xx or a 5xx is not "gone".
func TestConnectSessionGone(t *testing.T) {
	for status, gone := range map[int]bool{http.StatusNotFound: true, http.StatusGone: true, http.StatusInternalServerError: false, http.StatusBadRequest: false} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		_, err := NewDialer(ts.Client(), testConfig(), nil).Connect(t.Context(), testEndpoint(ts.URL, TransportStreamableHTTP))
		ts.Close()
		require.Error(t, err, status)
		require.Equal(t, gone, IsSessionGone(err), "status %d: %v", status, err)
		if gone {
			require.ErrorIs(t, err, errors.ErrMCPUnavailable)
		}
	}
}
