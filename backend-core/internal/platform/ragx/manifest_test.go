package ragx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/ragx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

func manifestJSON(tools ...string) json.RawMessage {
	entries := make([]map[string]any, 0, len(tools))
	for _, name := range tools {
		entries = append(entries, map[string]any{
			"name": name, "description": "d " + name, "route": "/tools/" + name, "timeoutMs": 25000,
			"failureMode": "skip", "readOnly": true, "idempotent": true, "public": true,
			"inputSchema": map[string]any{"type": "object", "additionalProperties": false,
				"properties": map[string]any{"query": map[string]any{"type": "string"}}},
		})
	}
	raw, _ := json.Marshal(map[string]any{"schemaVersion": 1, "id": "ragx", "name": "ragx", "version": "0.1.0", "tools": entries})
	return raw
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestKBManifest_FetchesOnceWithinTTL(t *testing.T) {
	calls := 0
	clock := newFakeClock()
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) {
		calls++
		return manifestJSON("kb_search", "kb_read_section", "kb_outline", "kb_list_documents"), nil
	}, 5*time.Minute, clock.Now, discardLogger())
	ctx := tenant.WithID(context.Background(), "org-a")
	tools, fromManifest := m.Tools(ctx)
	require.True(t, fromManifest)
	require.Len(t, tools, 4)
	_, _ = m.Tools(ctx)
	require.Equal(t, 1, calls)
	clock.Advance(5*time.Minute + time.Second)
	_, _ = m.Tools(ctx)
	require.Equal(t, 2, calls)
}

func TestKBManifest_ConcurrentCallersShareOneFetch(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) {
		calls.Add(1)
		<-release
		return manifestJSON("kb_search"), nil
	}, time.Minute, time.Now, discardLogger())
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = m.Tools(tenant.WithID(context.Background(), "org-a")) }()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	require.Equal(t, int32(1), calls.Load())
}

func TestKBManifest_FallsBackToEmbeddedOnFirstFailure(t *testing.T) {
	logs := &bytes.Buffer{}
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) { return nil, errors.ErrRagxUnavailable },
		time.Minute, time.Now, slog.New(slog.NewJSONHandler(logs, nil)))
	tools, fromManifest := m.Tools(tenant.WithID(context.Background(), "org-a"))
	require.False(t, fromManifest)
	require.Nil(t, tools, "the caller uses its embedded definitions")
	require.Contains(t, logs.String(), "ragx manifest unavailable")
}

func TestKBManifest_InvalidManifestKeepsLastGood(t *testing.T) {
	clock := newFakeClock()
	logs := &bytes.Buffer{}
	answers := []json.RawMessage{
		manifestJSON("kb_search"),
		json.RawMessage(`{"schemaVersion":1,"id":"ragx","name":"ragx","version":"0.1.0","tools":[{"name":"kb_search","description":"d","route":"/tools/kb_search","inputSchema":{"type":"object"}}]}`),
	}
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) {
		a := answers[0]
		answers = answers[1:]
		return a, nil
	}, time.Minute, clock.Now, slog.New(slog.NewJSONHandler(logs, nil)))
	ctx := tenant.WithID(context.Background(), "org-a")
	first, _ := m.Tools(ctx)
	clock.Advance(2 * time.Minute)
	second, fromManifest := m.Tools(ctx)
	require.True(t, fromManifest)
	require.Equal(t, first, second, "an open schema is never adopted")
	require.Contains(t, logs.String(), "ragx manifest invalid")
}

func TestKBManifest_UnknownToolIgnored(t *testing.T) {
	logs := &bytes.Buffer{}
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) {
		return manifestJSON("kb_search", "kb_summarize"), nil
	}, time.Minute, time.Now, slog.New(slog.NewJSONHandler(logs, nil)))
	tools, _ := m.Tools(tenant.WithID(context.Background(), "org-a"))
	require.Len(t, tools, 1)
	require.Equal(t, "kb_search", tools[0].Name)
	require.Contains(t, logs.String(), "ragx manifest tool ignored")
}

func TestKBManifest_FailedRefreshIsNotRetriedBeforeTheTTL(t *testing.T) {
	calls := 0
	clock := newFakeClock()
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) { calls++; return nil, errors.ErrRagxUnavailable },
		time.Minute, clock.Now, discardLogger())
	ctx := tenant.WithID(context.Background(), "org-a")
	_, _ = m.Tools(ctx)
	_, _ = m.Tools(ctx)
	require.Equal(t, 1, calls, "a down ragx must not add a request timeout to every run")
	clock.Advance(time.Minute + time.Second)
	_, _ = m.Tools(ctx)
	require.Equal(t, 2, calls)
}

func TestKBManifest_CountIsTheCachedKnownTools(t *testing.T) {
	m := ragx.NewKBManifest(func(context.Context) (json.RawMessage, error) {
		return manifestJSON("kb_search", "kb_outline"), nil
	}, time.Minute, time.Now, discardLogger())
	require.Zero(t, m.Count(), "nothing is cached before the first fetch")
	_, _ = m.Tools(tenant.WithID(context.Background(), "org-a"))
	require.Equal(t, 2, m.Count())
}
