package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestWorker_ReadyzBoundsUnreachableRedis(t *testing.T) {
	t.Run("closed port", func(t *testing.T) {
		assertWorkerReadyzBound(t, &redis.Options{Addr: freeAddr(t)})
	})
	t.Run("unresponsive connection", func(t *testing.T) {
		assertWorkerReadyzBound(t, &redis.Options{Dialer: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			t.Cleanup(func() { _ = server.Close() })
			return client, nil
		}})
	})
}

func assertWorkerReadyzBound(t *testing.T, options *redis.Options) {
	t.Helper()
	const probeTimeout = 100 * time.Millisecond
	rt, logs := workerRuntime(t, workerEnv{}, "", time.Second)
	rt.cfg.ReadinessTimeout = probeTimeout
	// A closed pool fails immediately, leaving the Redis retry path under test.
	pool, err := pgxpool.New(t.Context(), "postgres://unused:unused@127.0.0.1:1/unused")
	require.NoError(t, err)
	pool.Close()
	client := redis.NewClient(options)
	t.Cleanup(func() { _ = client.Close() })
	probeClient := newWorkerProbeClient(client)
	t.Cleanup(func() { _ = probeClient.Close() })
	handler := rt.workerHandler(pool, probeClient)
	response := httptest.NewRecorder()
	started := time.Now()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	elapsed := time.Since(started)
	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	require.Less(t, elapsed, probeTimeout+50*time.Millisecond, "readiness must bound default Redis retries")
	require.NotEmpty(t, logs.records(t), "probe failures still pass through the logging middleware")
}
