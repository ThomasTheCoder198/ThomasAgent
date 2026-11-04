package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

const (
	ModelCacheRead         = "read"
	ModelCacheRefresh      = "refresh"
	ModelCacheInvalidate   = "invalidate"
	labelCacheOperation    = "operation"
	ModelCacheHit          = "hit"
	ModelCacheMiss         = "miss"
	ModelCacheError        = "error"
	labelResult            = "result"
	modelCacheRequestsName = "core_model_cache_requests_total"
	modelCacheDurationName = "core_model_cache_duration_seconds"
)

func (m *Metrics) addModelCache(buckets []float64) {
	m.modelCacheRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: modelCacheRequestsName, Help: "Selectable model cache requests by operation and result.",
	}, []string{labelCacheOperation, labelResult})
	m.modelCacheDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: modelCacheDurationName, Help: "Seconds spent reading, refilling, refreshing or invalidating the model cache.", Buckets: buckets,
	}, []string{labelCacheOperation, labelResult})
	m.registry.MustRegister(m.modelCacheRequests, m.modelCacheDuration)
}

func (m *Metrics) ObserveModelCache(operation, result string, elapsed time.Duration) {
	switch operation {
	case ModelCacheRead, ModelCacheRefresh, ModelCacheInvalidate:
	default:
		operation = ModelCacheRead
	}
	switch result {
	case ModelCacheHit, ModelCacheMiss, ModelCacheError:
	default:
		result = ModelCacheError
	}
	m.modelCacheRequests.WithLabelValues(operation, result).Inc()
	m.modelCacheDuration.WithLabelValues(operation, result).Observe(elapsed.Seconds())
}
