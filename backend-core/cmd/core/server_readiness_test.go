package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	apperrors "github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	apiProbeTimeout = 100 * time.Millisecond
	// Slack for scheduler load on busy hosts; still far below the multi-second default Redis dial/retry path it guards.
	probeSchedulingMargin = 500 * time.Millisecond
)

// blockingDependency models a hung Postgres or Redis: it only returns when the probe context ends.
type blockingDependency struct{}

func (blockingDependency) Ping(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

type readyDependency struct{}

func (readyDependency) Ping(context.Context) error { return nil }

func hangingDialer(t *testing.T) func(context.Context, string, string) (net.Conn, error) {
	return func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		t.Cleanup(func() { _ = server.Close() })
		return client, nil
	}
}

func apiHealthHandler(t *testing.T, deps map[string]httpx.ReadinessDependency) http.Handler {
	t.Helper()
	gin.SetMode(gin.ReleaseMode)
	engine := httpx.NewRouter(httpx.NewSlogErrorLogger(slog.New(slog.NewJSONHandler(io.Discard, nil))))
	mountHealthRoutes(engine, middlewares{health: deps, readinessTimeout: apiProbeTimeout})
	return engine
}

func TestAPI_ReadyzAnswersWithinTheReadinessTimeoutWhenADependencyHangs(t *testing.T) {
	handler := apiHealthHandler(t, map[string]httpx.ReadinessDependency{
		postgresDependency: readyDependency{},
		redisDependency:    blockingDependency{},
	})
	response := httptest.NewRecorder()
	started := time.Now()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	elapsed := time.Since(started)

	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	require.Less(t, elapsed, apiProbeTimeout+50*time.Millisecond)
	// Rule 4: a 5xx body exposes only INTERNAL_ERROR and the request id; the failing dependency is logged, not returned.
	var body struct {
		Error httpx.ErrorDetail `json:"error"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, string(apperrors.CodeInternalError), body.Error.Code)
	require.Empty(t, body.Error.Details)
	require.NotEmpty(t, body.Error.RequestID)
}

func TestAPI_ReadyzIsReadyWhenDependenciesAnswer(t *testing.T) {
	handler := apiHealthHandler(t, map[string]httpx.ReadinessDependency{
		postgresDependency: readyDependency{},
		redisDependency:    readyDependency{},
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), httpx.ReadinessStatus)
}

func TestAPI_ReadyzBoundsUnreachableRedis(t *testing.T) {
	cases := map[string]*redis.Options{
		"closed port":             {Addr: freeAddr(t)},
		"unresponsive connection": {Dialer: hangingDialer(t)},
	}
	for name, options := range cases {
		t.Run(name, func(t *testing.T) {
			rt, _ := workerRuntime(t, workerEnv{}, "", time.Second)
			// A closed pool fails at once, leaving the Redis retry path under test.
			pool, err := pgxpool.New(t.Context(), "postgres://unused:unused@127.0.0.1:1/unused")
			require.NoError(t, err)
			pool.Close()
			client := redis.NewClient(options)
			t.Cleanup(func() { _ = client.Close() })
			probeClient := newProbeClient(client)
			t.Cleanup(func() { _ = probeClient.Close() })
			handler := apiHealthHandler(t, rt.readinessChecks(pool, probeClient))
			response := httptest.NewRecorder()
			started := time.Now()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			require.Equal(t, http.StatusServiceUnavailable, response.Code)
			require.Less(t, time.Since(started), apiProbeTimeout+probeSchedulingMargin, "readiness must bound default Redis retries")
		})
	}
}
