package metrics

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestModelCacheMetricsHaveBoundedResults(t *testing.T) {
	m := New([]float64{0.1, 1}, []float64{0.1, 1})
	for _, result := range []string{ModelCacheHit, ModelCacheMiss, ModelCacheError, "arbitrary-provider-id"} {
		m.ObserveModelCache(ModelCacheRead, result, time.Millisecond)
	}
	r := httptest.NewRecorder()
	m.Handler().ServeHTTP(r, httptest.NewRequest("GET", "/metrics", nil))
	require.Contains(t, r.Body.String(), `core_model_cache_requests_total{operation="read",result="hit"} 1`)
	require.Contains(t, r.Body.String(), `core_model_cache_requests_total{operation="read",result="miss"} 1`)
	require.Contains(t, r.Body.String(), `core_model_cache_requests_total{operation="read",result="error"} 2`)
	require.Contains(t, r.Body.String(), `core_model_cache_duration_seconds_count{operation="read",result="hit"} 1`)
	require.NotContains(t, r.Body.String(), "arbitrary-provider-id")
}
