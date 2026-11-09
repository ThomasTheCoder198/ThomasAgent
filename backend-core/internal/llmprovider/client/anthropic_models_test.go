package client

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
)

func TestCatalogAnthropicListUsesAnthropicHeadersAndTheV1Path(t *testing.T) {
	var path, key, version, auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, key, version, auth = r.URL.Path, r.Header.Get("x-api-key"), r.Header.Get("anthropic-version"), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"data":[{"id":"claude-sonnet-4-5","display_name":"Claude Sonnet 4.5","type":"model"}],"has_more":false}`)
	}))
	defer server.Close()
	cat := catalogForTest(server.Client(), 4096, 1, nil)

	models, err := cat.ListModels(platformContext(t.Context()), uuid.New(), model.KindAnthropic, server.URL+"/anthropic", secretKey)

	require.NoError(t, err)
	require.Equal(t, "/anthropic/v1/models", path, "a gateway prefix keeps its place before /v1")
	require.Equal(t, secretKey, key)
	require.Equal(t, AnthropicVersion, version)
	require.Empty(t, auth)
	require.Len(t, models, 1)
	require.Equal(t, "claude-sonnet-4-5", models[0].ModelRef)
	require.Equal(t, "Claude Sonnet 4.5", models[0].DisplayName)
}

func TestCatalogAnthropicDefaultBaseURLAlreadyEndsInV1(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = io.WriteString(w, `{"data":[]}`)
	}))
	defer server.Close()
	cat := catalogForTest(server.Client(), 4096, 1, nil)
	_, err := cat.ListModels(platformContext(t.Context()), uuid.New(), model.KindAnthropic, server.URL+"/v1", secretKey)
	require.NoError(t, err)
	require.Equal(t, "/v1/models", path)
}

func TestCatalogWithoutAListEndpointSaysSyncIsUnsupported(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		cat := catalogForTest(server.Client(), 4096, 3, nil)
		_, err := cat.ListModels(platformContext(t.Context()), uuid.New(), model.KindAnthropic, server.URL, secretKey)
		require.Equal(t, errors.CodeLLMProviderSyncUnsupported, code(t, err), status)
		server.Close()
	}
}

func TestCatalogRejectedKeyStaysRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer server.Close()
	cat := catalogForTest(server.Client(), 4096, 1, nil)
	_, err := cat.ListModels(platformContext(t.Context()), uuid.New(), model.KindAnthropic, server.URL, secretKey)
	require.Equal(t, errors.CodeLLMProviderRejected, code(t, err))
}
