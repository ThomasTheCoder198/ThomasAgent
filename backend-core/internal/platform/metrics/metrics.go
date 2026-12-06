package metrics

import (
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	OutcomeSuccess    = "success"
	OutcomeError      = "error"
	OutcomeRetry      = "retry"
	OutcomeDeadLetter = "dead_letter"

	TokenKindInput     = "input"
	TokenKindOutput    = "output"
	TokenKindCached    = "cached"
	TokenKindReasoning = "reasoning"

	otherMethod        = "OTHER"
	statusClassDivisor = 100
	statusClassFormat  = "%dxx"
	exemplarRequestID  = "request_id"

	labelMethod      = "method"
	labelRoute       = "route"
	labelStatusClass = "status_class"
	labelProvider    = "provider"
	labelModel       = "model"
	labelRole        = "role"
	labelOutcome     = "outcome"
	labelKind        = "kind"
	labelTarget      = "target"
	labelStream      = "stream"
	labelApp         = "app"
	labelTool        = "tool"
	labelLimit       = "limit"
	labelScope       = "scope"

	httpRequestsName     = "http_server_requests_total"
	httpDurationName     = "http_server_request_duration_seconds"
	outboundRequestsName = "outbound_requests_total"
	outboundDurationName = "outbound_request_duration_seconds"
	outboxPendingName    = "outbox_pending"
	outboxLagName        = "outbox_relay_lag_seconds"
	jobsProcessedName    = "jobs_processed_total"
	jobsDeadLetteredName = "jobs_dlq_total"
	llmCallsName         = "llm_calls_total"
	llmTokensName        = "llm_tokens_total"
	llmCostName          = "llm_cost_usd_total"
	llmDurationName      = "llm_call_duration_seconds"
	llmTTFTName          = "llm_ttft_seconds"
	chatRunQueueName     = "chat_run_queue_seconds"
	chatRunsName         = "chat_runs_total"
	chatRunDurationName  = "chat_run_duration_seconds"
	jobDurationName      = "job_duration_seconds"
	toolCallsName        = "tool_calls_total"
	toolDurationName     = "tool_call_duration_seconds"
	outboxPublishName    = "outbox_publish_total"
	outboxPublishDurName = "outbox_publish_duration_seconds"
	widgetSessionsName   = "core_widget_sessions_total"
	widgetLimitedName    = "core_widget_rate_limited_total"
	widgetBlockedName    = "core_widget_budget_blocked_total"
	mcpRequestsName      = "core_mcp_server_requests_total"
	mcpDurationName      = "core_mcp_server_request_seconds"
)

// Unknown client verbs share one label so arbitrary text cannot add series.
func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodConnect, http.MethodOptions, http.MethodTrace:
		return method
	default:
		return otherMethod
	}
}

type LLMObservation struct {
	Provider, Model, Role, Outcome                           string
	InputTokens, OutputTokens, CachedTokens, ReasoningTokens int64
	CostUSD                                                  float64
	Duration, TTFT                                           time.Duration
}

// Metrics owns its registry; one instance is built at startup and injected, so tests never share global state.
type Metrics struct {
	registry           *prometheus.Registry
	httpRequests       *prometheus.CounterVec
	httpDuration       *prometheus.HistogramVec
	outboundRequests   *prometheus.CounterVec
	outboundDuration   *prometheus.HistogramVec
	outboxPending      prometheus.Gauge
	outboxLag          prometheus.Gauge
	jobsProcessed      *prometheus.CounterVec
	jobsDeadLettered   *prometheus.CounterVec
	llmCalls           *prometheus.CounterVec
	llmTokens          *prometheus.CounterVec
	llmCost            *prometheus.CounterVec
	llmDuration        *prometheus.HistogramVec
	llmTTFT            *prometheus.HistogramVec
	chatRunQueue       prometheus.Histogram
	chatRuns           *prometheus.CounterVec
	chatRunDuration    *prometheus.HistogramVec
	jobDuration        *prometheus.HistogramVec
	toolCalls          *prometheus.CounterVec
	toolDuration       *prometheus.HistogramVec
	outboxPublish      *prometheus.CounterVec
	outboxPublishDur   *prometheus.HistogramVec
	widgetSessions     *prometheus.CounterVec
	widgetLimited      *prometheus.CounterVec
	widgetBlocked      *prometheus.CounterVec
	mcpRequests        *prometheus.CounterVec
	mcpDuration        prometheus.Histogram
	modelCacheRequests *prometheus.CounterVec
	modelCacheDuration *prometheus.HistogramVec
	googleSync         *prometheus.CounterVec
	authGoogleLogin    *prometheus.CounterVec
	attachmentRequests *prometheus.CounterVec
	mailDeliveries     *prometheus.CounterVec
	mailDeliveryDur    *prometheus.HistogramVec
}

func New(httpBuckets, llmBuckets []float64) *Metrics {
	collector := &Metrics{registry: prometheus.NewRegistry()}
	collector.addHTTP(httpBuckets)
	collector.addJobs(llmBuckets, httpBuckets)
	collector.addLLM(llmBuckets)
	collector.addChat(httpBuckets, llmBuckets)
	collector.addWidget()
	collector.addMCPServer(llmBuckets)
	collector.addModelCache(httpBuckets)
	collector.addGoogle()
	collector.addAuthGoogle()
	collector.addAttachment()
	collector.addMail(llmBuckets)
	collector.registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return collector
}

func (m *Metrics) addHTTP(buckets []float64) {
	m.httpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: httpRequestsName, Help: "HTTP requests served by core.",
	}, []string{labelMethod, labelRoute, labelStatusClass})
	m.httpDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: httpDurationName, Help: "HTTP request duration in seconds.", Buckets: buckets,
	}, []string{labelMethod, labelRoute, labelStatusClass})
	m.outboundRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: outboundRequestsName, Help: "Requests core sent to providers and ragx.",
	}, []string{labelTarget, labelOutcome})
	m.outboundDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: outboundDurationName, Help: "Outbound request duration in seconds.", Buckets: buckets,
	}, []string{labelTarget, labelOutcome})
	m.registry.MustRegister(m.httpRequests, m.httpDuration, m.outboundRequests, m.outboundDuration)
}

// addJobs registers the worker's job and relay metrics. Jobs, runs and tool calls last seconds, so they share the LLM
// buckets; an outbox publish is one XADD, so it shares the HTTP buckets.
func (m *Metrics) addJobs(longBuckets, shortBuckets []float64) {
	m.outboxPending = prometheus.NewGauge(prometheus.GaugeOpts{Name: outboxPendingName, Help: "Unpublished outbox rows."})
	m.outboxLag = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: outboxLagName, Help: "Age of the oldest unpublished outbox row in seconds.",
	})
	m.jobsProcessed = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: jobsProcessedName, Help: "Stream jobs handled, by outcome.",
	}, []string{labelStream, labelOutcome})
	m.jobsDeadLettered = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: jobsDeadLetteredName, Help: "Stream jobs moved to the dead-letter stream.",
	}, []string{labelStream})
	m.jobDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: jobDurationName, Help: "Stream and periodic job duration in seconds, by outcome.", Buckets: longBuckets,
	}, []string{labelStream, labelOutcome})
	m.outboxPublish = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: outboxPublishName, Help: "Outbox rows the relay published to a stream, by outcome.",
	}, []string{labelStream, labelOutcome})
	m.outboxPublishDur = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: outboxPublishDurName, Help: "Seconds the relay needed to publish one outbox row.", Buckets: shortBuckets,
	}, []string{labelStream, labelOutcome})
	m.toolCalls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: toolCallsName, Help: "Agent tool calls, by outcome.",
	}, []string{labelApp, labelTool, labelOutcome})
	m.toolDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: toolDurationName, Help: "Agent tool call duration in seconds.", Buckets: longBuckets,
	}, []string{labelApp, labelTool, labelOutcome})
	m.registry.MustRegister(m.outboxPending, m.outboxLag, m.jobsProcessed, m.jobsDeadLettered, m.jobDuration,
		m.outboxPublish, m.outboxPublishDur, m.toolCalls, m.toolDuration)
}

// addWidget registers the public widget counters (M7 R16); outcome and limit take a few fixed words.
func (m *Metrics) addWidget() {
	m.widgetSessions = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: widgetSessionsName, Help: "Visitor session requests on the public widget, by outcome.",
	}, []string{labelOutcome})
	m.widgetLimited = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: widgetLimitedName, Help: "Public widget requests refused by a rate limit, by limit.",
	}, []string{labelLimit})
	m.widgetBlocked = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: widgetBlockedName, Help: "Widget runs refused by a daily spend cap, by scope (platform, org, widget, visitor).",
	}, []string{labelScope})
	m.registry.MustRegister(m.widgetSessions, m.widgetLimited, m.widgetBlocked)
}

// addMCPServer registers the per-Agent MCP endpoint's metrics: outcome takes a few fixed words, and there is no key or
// Agent label, so the series count does not grow with the org's keys.
func (m *Metrics) addMCPServer(buckets []float64) {
	m.mcpRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: mcpRequestsName, Help: "MCP server requests (ask_agent calls and refused authentications), by outcome.",
	}, []string{labelOutcome})
	m.mcpDuration = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: mcpDurationName, Help: "MCP server request duration in seconds.", Buckets: buckets,
	})
	m.registry.MustRegister(m.mcpRequests, m.mcpDuration)
}

func (m *Metrics) addLLM(buckets []float64) {
	model := []string{labelProvider, labelModel, labelRole}
	m.llmCalls = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: llmCallsName, Help: "Model calls, by outcome.",
	}, append(append([]string{}, model...), labelOutcome))
	m.llmTokens = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: llmTokensName, Help: "Model tokens, by kind.",
	}, append(append([]string{}, model...), labelKind))
	m.llmCost = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: llmCostName, Help: "Model cost in US dollars (llm_usage in Postgres is the source of truth).",
	}, model)
	m.llmDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: llmDurationName, Help: "Model call duration in seconds.", Buckets: buckets,
	}, model)
	m.llmTTFT = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: llmTTFTName, Help: "Time to first token in seconds.", Buckets: buckets,
	}, model)
	m.registry.MustRegister(m.llmCalls, m.llmTokens, m.llmCost, m.llmDuration, m.llmTTFT)
}

// addChat registers the worker-side chat run metrics; the queue wait is small when healthy, so it shares the HTTP buckets.
func (m *Metrics) addChat(buckets, runBuckets []float64) {
	m.chatRunQueue = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: chatRunQueueName, Help: "Seconds a chat run waited between its outbox insert and a worker claim.", Buckets: buckets,
	})
	m.chatRuns = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: chatRunsName, Help: "Chat runs a worker settled, by outcome (completed, cancelled, failed, lease_lost).",
	}, []string{labelOutcome})
	m.chatRunDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: chatRunDurationName, Help: "Seconds from a worker's claim to the run's end, by outcome.", Buckets: runBuckets,
	}, []string{labelOutcome})
	m.registry.MustRegister(m.chatRunQueue, m.chatRuns, m.chatRunDuration)
}

// Handler serves OpenMetrics so Prometheus receives the request_id exemplars.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{EnableOpenMetrics: true})
}

func (m *Metrics) ObserveHTTP(method, route string, status int, elapsed time.Duration, requestID string) {
	method = normalizeMethod(method)
	class := fmt.Sprintf(statusClassFormat, status/statusClassDivisor)
	m.httpRequests.WithLabelValues(method, route, class).Inc()
	observe(m.httpDuration.WithLabelValues(method, route, class), elapsed.Seconds(), requestID)
}

func (m *Metrics) ObserveOutbound(target, outcome string, elapsed time.Duration) {
	m.outboundRequests.WithLabelValues(target, outcome).Inc()
	m.outboundDuration.WithLabelValues(target, outcome).Observe(elapsed.Seconds())
}

// RegisterJobStream gives Prometheus a zero baseline before failures create the first increment.
func (m *Metrics) RegisterJobStream(stream string) {
	m.jobsDeadLettered.WithLabelValues(stream)
}

func (m *Metrics) ObserveJob(stream, outcome string) {
	m.jobsProcessed.WithLabelValues(stream, outcome).Inc()
	if outcome == OutcomeDeadLetter {
		m.jobsDeadLettered.WithLabelValues(stream).Inc()
	}
}

func (m *Metrics) SetOutboxBacklog(pending int, oldest time.Duration) {
	m.outboxPending.Set(float64(pending))
	m.outboxLag.Set(oldest.Seconds())
}

func (m *Metrics) ObserveLLMCall(observation LLMObservation) {
	m.llmCalls.WithLabelValues(observation.Provider, observation.Model, observation.Role, observation.Outcome).Inc()
	for kind, count := range map[string]int64{
		TokenKindInput: observation.InputTokens, TokenKindOutput: observation.OutputTokens, TokenKindCached: observation.CachedTokens, TokenKindReasoning: observation.ReasoningTokens,
	} {
		if count > 0 {
			m.llmTokens.WithLabelValues(observation.Provider, observation.Model, observation.Role, kind).Add(float64(count))
		}
	}
	if observation.CostUSD > 0 {
		m.llmCost.WithLabelValues(observation.Provider, observation.Model, observation.Role).Add(observation.CostUSD)
	}
	m.llmDuration.WithLabelValues(observation.Provider, observation.Model, observation.Role).Observe(observation.Duration.Seconds())
	if observation.TTFT > 0 {
		m.llmTTFT.WithLabelValues(observation.Provider, observation.Model, observation.Role).Observe(observation.TTFT.Seconds())
	}
}

func observe(observer prometheus.Observer, value float64, requestID string) {
	if exemplar, ok := observer.(prometheus.ExemplarObserver); ok && requestID != "" {
		exemplar.ObserveWithExemplar(value, prometheus.Labels{exemplarRequestID: requestID})
		return
	}
	observer.Observe(value)
}

// ObserveChatRunQueue records how long a run waited for a worker (amendment W9).
func (m *Metrics) ObserveChatRunQueue(waited time.Duration) {
	m.chatRunQueue.Observe(waited.Seconds())
}

func (m *Metrics) ObserveJobDuration(stream, outcome string, elapsed time.Duration) {
	m.jobDuration.WithLabelValues(stream, outcome).Observe(elapsed.Seconds())
}

// ObserveChatRun records how a claimed run ended; the outcome is one of a few fixed words, never an error message.
func (m *Metrics) ObserveChatRun(outcome string, elapsed time.Duration) {
	m.chatRuns.WithLabelValues(outcome).Inc()
	m.chatRunDuration.WithLabelValues(outcome).Observe(elapsed.Seconds())
}

func (m *Metrics) ObserveToolCall(app, tool, outcome string, elapsed time.Duration) {
	m.toolCalls.WithLabelValues(app, tool, outcome).Inc()
	m.toolDuration.WithLabelValues(app, tool, outcome).Observe(elapsed.Seconds())
}

func (m *Metrics) ObserveOutboxPublish(stream, outcome string, elapsed time.Duration) {
	m.outboxPublish.WithLabelValues(stream, outcome).Inc()
	m.outboxPublishDur.WithLabelValues(stream, outcome).Observe(elapsed.Seconds())
}

// ObserveWidgetSession counts a visitor session request; outcome is created, resumed or rejected.
func (m *Metrics) ObserveWidgetSession(outcome string) {
	m.widgetSessions.WithLabelValues(outcome).Inc()
}

// ObserveWidgetBudgetBlocked counts a refusal by the cap of the named scope.
func (m *Metrics) ObserveWidgetBudgetBlocked(scope string) {
	m.widgetBlocked.WithLabelValues(scope).Inc()
}

// ObserveMCPRequest counts one MCP server request and its duration; outcome is ok, refused, failed, unauthorized or
// rate_limited.
func (m *Metrics) ObserveMCPRequest(outcome string, duration time.Duration) {
	m.mcpRequests.WithLabelValues(outcome).Inc()
	m.mcpDuration.Observe(duration.Seconds())
}

// ObserveWidgetRateLimited counts a refusal by the named limit.
func (m *Metrics) ObserveWidgetRateLimited(limit string) {
	m.widgetLimited.WithLabelValues(limit).Inc()
}
