package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/metrics"
)

type appOutboundCall struct{ target, outcome string }

type appOutboundRecorder struct{ calls []appOutboundCall }

func (r *appOutboundRecorder) ObserveOutbound(target, outcome string, _ time.Duration) {
	r.calls = append(r.calls, appOutboundCall{target, outcome})
}

func TestContainer_AppClientUsesGuardedInstrumentedTransport(t *testing.T) {
	var reached atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	defer server.Close()
	recorder := &appOutboundRecorder{}
	client, err := newAppHTTPClient(config.CustomAppConfig{MaxTimeout: time.Second, ConnectTimeout: time.Second}, recorder)
	require.NoError(t, err)

	require.Equal(t, "outbound.instrumentedTransport", fmt.Sprintf("%T", client.Transport), "the guard sits inside the metrics")
	require.Zero(t, client.Timeout, "each call's deadline comes from its context, not from the client")
	require.NotNil(t, client.CheckRedirect)

	// A loopback http destination that is not allowlisted is refused by the guard, and the metrics still see the call.
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, nil)
	require.NoError(t, err)
	response, err := client.Do(request) //nolint:bodyclose // the guard refuses the request, so there is no response
	require.Nil(t, response)
	require.ErrorIs(t, err, errors.ErrAppDestinationRejected)
	require.Zero(t, reached.Load())
	require.Equal(t, []appOutboundCall{{"app", metrics.OutcomeError}}, recorder.calls)
}

func TestContainer_AppClientRejectsAnInvalidGuardConfig(t *testing.T) {
	_, err := newAppHTTPClient(config.CustomAppConfig{}, nil)
	require.Error(t, err, "a zero MaxTimeout stops startup instead of building a client that never times out")
}
