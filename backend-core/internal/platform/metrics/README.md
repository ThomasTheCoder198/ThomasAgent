# Metrics

## Purpose
Owns core's Prometheus registry and every metric core exports: HTTP RED (with `request_id` exemplars), outbound
calls, outbox backlog, stream jobs, LLM calls, and the Go/process runtime collectors. It does not decide where
metrics are served (`cmd/core`) or when they are recorded (the instrumented packages).

## Entry points
- `New(httpBuckets, llmBuckets)` — `cmd/core` at startup, from `config.MetricsConfig`.
- `Handler()` — the internal `/metrics` listener (OpenMetrics, so exemplars survive).
- `RegisterJobStream(stream)` — consumer startup emits the DLQ counter at zero before failures occur.
- `ObserveChatRunQueue` — `chat_run_queue_seconds`, the wait between a chat run's outbox insert and a worker's claim (no labels), called by `chat/worker`.
- `ObserveHTTP`, `ObserveOutbound`, `ObserveJob`, `SetOutboxBacklog`, `ObserveLLMCall` — called through small
  interfaces declared by `httpx`, `llmprovider`, `outbound`, `jobs` and `calllog`.

## Dependencies
- Uses: `github.com/prometheus/client_golang` v1.24.1. Must not import `config` (config imports outbound, which uses
  this package's outcome constants).
- Used by: `cmd/core`, `httpx`, `llmprovider`, `outbound`, `jobs`, `calllog`.

## Run & test
```bash
cd backend-core
go test ./internal/platform/metrics -count=1
```

## Conventions
Labels take bounded values only (spec 2026-10-06 §5): method (unknown verbs become `OTHER`), route pattern or
`unmatched`, status class, provider kind, model, role, outcome, token kind, target, stream. Never `request_id`,
`user_id` or `tenant_id`; the request id is a histogram exemplar. `llm_cost_usd_total` is for dashboards;
`llm_usage` in Postgres is the source of truth for cost.

Consumers register their configured stream before processing jobs. This creates a zero-valued
`jobs_dlq_total` series so Prometheus can observe the first dead-letter increment; registration is
idempotent and preserves an existing counter. Prometheus must scrape the baseline before the increment
to count that event with `increase`.

New worker-boundary metrics (E2E fix round B2), all low-cardinality (no request_id, run_id or tenant label): `job_duration_seconds{stream,outcome}` (stream consumers and `periodic:<name>` jobs), `chat_runs_total{outcome}` and `chat_run_duration_seconds{outcome}` (outcome: completed, cancelled, failed, lease_lost), `tool_calls_total{app,tool,outcome}` and `tool_call_duration_seconds{app,tool,outcome}`, `outbox_publish_total{stream,outcome}` and `outbox_publish_duration_seconds{stream,outcome}`. `llm_ttft_seconds` now has samples because `llm.call` carries the time to first token; `llm_cost_usd_total` only moves for providers that report a cost (OpenRouter).

## Common failures
- Missing request metrics → inject the registry into the HTTP, outbound and job boundaries; registration alone does not record calls.
- No exemplars in Grafana → scrape not in OpenMetrics or Prometheus started without `--enable-feature=exemplar-storage`.

Public widget (M7 7.3-1): `core_widget_sessions_total{outcome}` (`created|resumed|rejected`) and `core_widget_rate_limited_total{limit}` (`session_ip` so far). Neither carries a widget key, visitor or IP.

Agent MCP server: `core_mcp_server_requests_total{outcome}` (`ok|refused|failed|unauthorized|rate_limited`) and `core_mcp_server_request_seconds` count `ask_agent` calls and refused MCP authentications. There is no key or Agent label, so the series count does not grow with the org's keys.

## Model cache
`core_model_cache_requests_total` and `core_model_cache_duration_seconds` use bounded labels `operation` (`read`, `refresh`, `invalidate`) and `result` (`hit`, `miss`, `error`). Read hits return snapshots; successful refills, refreshes and invalidations record miss; failures record error. No model, provider, tenant or request ID labels are emitted. `ObserveModelCache` normalizes unexpected results to error.

Widget spend caps (M7 7.4-3): `core_widget_budget_blocked_total{scope}` (`platform|org|widget|visitor`). Platform, org and widget scopes count once per widget and day (the operator alert, Grafana rule `core-widget-budget-blocked`); `visitor` counts every refused message.

`core_auth_google_login_total{outcome}` (`auth_google.go`, RBAC B7) counts Google sign-in callbacks; the outcome set is the `AuthGoogle*` constants and `ObserveAuthGoogleLogin` maps anything else to `error`.

`core_mail_deliveries_total{provider,outcome}` and `core_mail_delivery_duration_seconds{provider,outcome}` (`mail.go`, F3) record RED metrics for the generic mail delivery pipeline; `ObserveMailDelivery` bounds `outcome` to the `MailOutcome*` constants (`error` otherwise) and never emits addresses, subjects, or tenant ids.
