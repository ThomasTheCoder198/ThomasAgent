# Logging

## Purpose
Owns JSON logs, secret redaction and request correlation.

## Entry points
- `NewLogger(writer, level, service, environment, otelHandler)`, `ParseLevel`, `RedactValue`, `RedactConnectionURLs`, `FieldDurationMS`, `FieldApprovalID` (`approval_id`, the one name of a tool approval in a log line: the chat run and the conversation store both use it)
- The handler adds `request_id` from `requestid.FromContext`; `platform/requestid` owns the id format and its context helpers.

## Dependencies
- Uses: slog; consumed by core and HTTP boundaries

## Run & test
```bash
cd backend-core
go test ./internal/platform/logging/... -count=1
```

## Conventions
See the [shared naming glossary](../../../../docs/glossary.md) for terms used across services.
Secret leaf keys and bearer/sk values are redacted in JSON and OTEL, including bound attributes and groups. Usage token counters remain visible. The configured level applies to both sinks. Do not log raw document content or opaque objects containing credentials. `RedactConnectionURLs` removes Postgres/Redis DSNs echoed by dependency errors before they reach logs.

Secret key matching preserves camelCase and acronym boundaries (`accessToken`, `clientSecret`, `APIKey`, `privateKey`) alongside snake_case and header names. `inputTokens`/`input_tokens` and `tokenCount`/`token_count` remain usage counters. This shared policy applies to stdout, OTLP, ancestor groups and structured call content.

`ParseLevel` owns the supported level names (debug/info/warn/error). Both startup configuration and `NewLogger` use it; unknown names return errors instead of silently choosing Info. `NewLogger` returns a logger and an error.

The multiHandler attempts every enabled sink and returns their joined errors, including JSON writer failures. An OTEL failure still allows the JSON line to be written. Callers using `slog.Logger` should know its convenience logging methods discard handler errors; call `Handler().Handle` when the write result is needed.

### Log field contract

JSON records always include `ts`, `level`, `msg`, `service`, and `env`. `ts` replaces slog's top-level `time` field and uses UTC RFC3339Nano; nested application fields named `time` retain their names and values. Logger construction receives the service and environment from typed config.

A request id stored with `requestid.NewContext` adds `request_id`; absent context omits it. The request middleware accepts `X-Request-Id` only when it matches the shared pattern, otherwise generates one, and stores the same value in context and the response header. Handler, access, job and boundary error logs receive it automatically; callers do not repeat it as an explicit attribute. Core logs carry no `trace_id`/`span_id`.

OTLP records use their native timestamp, severity, and body fields for `ts`, `level`, and `msg`. They receive the same service, environment, and request attributes as JSON records. Both outputs apply the configured level and redaction policy.

Values that are a `uuid.UUID` (any `fmt.Stringer` array) or a named string type (a status enum) are logged as plain strings in every sink, so the OTel export carries `run_id` as text and `status` as the word, not a byte array or `unhandled: ...`.

## Common failures
- Invalid log level causes startup to fail; use debug, info, warn, or error.
- Sink write errors can be inspected from the handler return value with `errors.Is`.

Secret ancestor group names also redact descendants for both direct groups and derived loggers.

String-key maps (including typed maps) and nested slices/arrays are recursively copied and redacted before either sink receives them. Byte slices retain their binary encoding; opaque objects are outside this container policy. Input containers are not mutated.
