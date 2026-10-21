package telemetry

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
)

type receivedExport struct{ path, authorization string }

func TestSetupTracing_EmptyEndpointRecordsNothing(t *testing.T) {
	tracing, err := SetupTracing(t.Context(), "core-test", "test", config.TracesConfig{Project: "p"})
	require.NoError(t, err)
	_, span := tracing.Provider.Tracer("test").Start(t.Context(), "x")
	require.False(t, span.IsRecording())
	span.End()
	require.NoError(t, tracing.Shutdown(t.Context()))
}

func TestSetupTracing_PostsSpansToTheFullURLWithTheKey(t *testing.T) {
	received := make(chan receivedExport, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case received <- receivedExport{path: r.URL.Path, authorization: r.Header.Get("Authorization")}:
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	tracing, err := SetupTracing(t.Context(), "core-test", "test",
		config.TracesConfig{OTLPEndpoint: server.URL + "/v1/traces", APIKey: "phoenix-key", Project: "thomas-core"})
	require.NoError(t, err)

	_, span := tracing.Provider.Tracer("test").Start(t.Context(), "chat.run")
	span.End()
	_ = tracing.Shutdown(t.Context()) // flushes the batch

	select {
	case got := <-received:
		require.Equal(t, "/v1/traces", got.path, "the configured URL is used as is")
		require.Equal(t, "Bearer phoenix-key", got.authorization)
	case <-time.After(exportWait):
		t.Fatal("no span export reached the configured URL")
	}
}
