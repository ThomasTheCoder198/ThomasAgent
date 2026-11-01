package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

type readinessPingFunc func(context.Context) error

func (f readinessPingFunc) Ping(ctx context.Context) error { return f(ctx) }

func TestMountHealth_ReadinessJudgesEachDependencyOnItsOwn(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		postgresHangs, redisHangs bool
		wantDetails               string
	}{
		{"first dependency hangs", true, false, `{"postgres":"unreachable"}`},
		{"second dependency hangs", false, true, `{"redis":"unreachable"}`},
		{"both dependencies hang", true, true, `{"postgres":"unreachable","redis":"unreachable"}`},
		{"both dependencies ready", false, false, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logged []*errors.AppError
			var returned atomic.Int32
			ping := func(hangs bool) ReadinessDependency {
				return readinessPingFunc(func(ctx context.Context) error {
					defer returned.Add(1)
					if hangs {
						<-ctx.Done()
					}
					return ctx.Err()
				})
			}
			r := NewRouter(func(_ context.Context, e *errors.AppError) { logged = append(logged, e) })
			r.Use(LimitRequestDuration(50 * time.Millisecond))
			MountHealth(r, map[string]ReadinessDependency{
				"postgres": ping(tc.postgresHangs),
				"redis":    ping(tc.redisHangs),
			})
			req := httptest.NewRequest(http.MethodGet, ReadinessPath, nil)
			req.Header.Set(requestid.Header, testRequestID)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			require.EqualValues(t, 2, returned.Load(), "all pings finish before the handler returns")
			response := decodeResponse(t, rec)
			if !tc.postgresHangs && !tc.redisHangs {
				require.Equal(t, http.StatusOK, rec.Code)
				require.JSONEq(t, `{"status":"ready"}`, string(response.Data))
				require.Equal(t, testRequestID, response.Meta.RequestID)
				require.Empty(t, logged)
				return
			}
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Equal(t, "INTERNAL_ERROR", response.Error.Code)
			require.Equal(t, testRequestID, response.Error.RequestID)
			require.Nil(t, response.Error.Details)
			require.NotContains(t, rec.Body.String(), "unreachable")
			require.Len(t, logged, 1)
			require.Equal(t, errors.CodeProviderUnavailable, logged[0].Code)
			details, err := json.Marshal(logged[0].Details)
			require.NoError(t, err)
			require.Equal(t, tc.wantDetails, string(details), "logged details retain deterministic JSON key order")
		})
	}
}

func TestMountHealth_ReadinessStartsAllPingsBeforeWaiting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	started := make(chan struct{}, 2)
	allStarted := make(chan bool, 1)
	go func() {
		for range 2 {
			select {
			case <-started:
			case <-ctx.Done():
				allStarted <- false
				return
			}
		}
		allStarted <- true
		cancel()
	}()
	ping := readinessPingFunc(func(ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	r := NewRouter(nil)
	MountHealth(r, map[string]ReadinessDependency{"postgres": ping, "redis": ping})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, ReadinessPath, nil))
	require.True(t, <-allStarted, "every ping starts while the shared request context is live")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}
