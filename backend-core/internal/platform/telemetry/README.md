# Telemetry

## Purpose
Owns core's OTLP log export, the chat-route trace export and their shutdown. Only spans core opens itself are exported
(plan M2b B2-4: `POST …/chat` → `chat.run` → `llm.call` / `tool.call`); everything else is correlated by `request_id`
(spec `2026-10-06-observability-split-design.md` §4.1, §1 row 5).

## Entry points
- `Setup(ctx, serviceName, env, logsEndpoint)` — `cmd/core` at startup; returns the slog handler passed to
  `logging.NewLogger` and a `Shutdown` that flushes pending records.
- `SetupTracing(ctx, serviceName, env, config.TracesConfig)` — `cmd/core` at startup (API and worker both); returns a
  `Tracing{Provider, Shutdown}`. An empty endpoint gives a no-op provider.

## Dependencies
- Uses: OpenTelemetry log SDK, `otlploghttp`, `otelslog`, the trace SDK and `otlptracehttp`, `platform/config`.
- Used by: `cmd/core`.

## Run & test
```bash
cd backend-core
go test ./internal/platform/telemetry -count=1
```

## Conventions
`CORE_LOGS_OTLP_ENDPOINT` is the complete logs URL, used as is: no `/v1/logs` is appended. VictoriaLogs
in `deploy/core`: `http://victorialogs:9428/insert/opentelemetry/v1/logs`.
Empty disables export; stdout JSON logs continue either way.

Traces: `CORE_TRACES_OTLP_ENDPOINT` is also a complete URL (Phoenix: `http://localhost:6006/v1/traces`); `CORE_TRACES_API_KEY`
(secret, `.env` only) becomes a bearer header and `CORE_TRACES_PROJECT` the `openinference.project.name` resource attribute.
The provider is never installed globally (`otel.SetTracerProvider` is not called), so Genkit's own spans, which carry
content, never leave the process. Prompt and answer text ride on spans only with `CORE_LLM_LOG_CONTENT=true`. Resource attributes (`service.name`,
`deployment.environment`) become VictoriaLogs stream fields; never add per-request values there. Shut down after
HTTP stops, with a caller-provided deadline.

## Common failures
- No spans in Phoenix → the endpoint lacks `/v1/traces` (config refuses a bare base URL), or a 401 from a missing
  `CORE_TRACES_API_KEY`, or `core-worker` lacks the same settings (the run's spans come from the worker) → fix `.env`.
- Logs missing in the backend → endpoint lacks the logs path or the backend is down → check
  `CORE_LOGS_OTLP_ENDPOINT`; core keeps serving and stdout still has every line.
