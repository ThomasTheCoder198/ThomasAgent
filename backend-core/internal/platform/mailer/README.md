# Mailer

## Purpose
Provides a provider-agnostic outbound email interface, provider factory, localized HTML template renderer, Redis-backed idempotency marker, and reusable job delivery pipeline. Transport implementations live in subpackages (`smtp/`).

## Entry points
- `mailer.Mailer` (`Send(ctx, Message) error`) — the interface consumers depend on.
- `mailer.New(cfg config.MailConfig) (Mailer, error)` and `mailer.ValidateProvider(name)` — pick and construct the configured provider (`CORE_MAIL_PROVIDER`, default `smtp` from `config.yaml`) from `mailer.DefaultRegistry()`; an unknown or empty provider returns `errors.ErrMailProviderUnknown`. `mailer.Registry` maps a provider name to a `Provider` (its factory and its `Configured` predicate); tests extend it with a fake provider. `mailer.Enabled(cfg)` asks the selected provider whether it is configured.
- `mailer.Message` — alias of `mailmsg.Message`, the provider-neutral message with `Validate()`.
- `mailer.Template[T]` / `mailer.MustHTMLTemplate` — localized `{Subject, Text, HTML}` rendering with `html/template` escaping built in.
- `mailer.NewRedisSentMarker(redis, keyPrefix)` — claim-then-confirm Redis idempotency marker keyed by `outbox_id`.
- `mailer.NewDeliveryHandler(DeliveryParams)` — reusable `jobs.Handler` taking a domain `mailer.Source` (`Load`, `MarkSent`, `MarkFailed`) and owning idempotency, retry/backoff, final-failure handling, RED metrics (`DeliveryRecorder`), boundary logs, and error classification.
- `smtp/` — SMTP transport with mandatory STARTTLS.
- `mailmsg/` — leaf package holding `Message`; both this package (registry) and every provider import it, which is why `mailer.Message` is an alias: the registry imports the providers, so a provider cannot import `mailer` back.

## Dependencies
- Uses: `internal/platform/{config,jobs,logging,metrics,retry}`, `internal/platform/mailer/{smtp,mailmsg}`, `internal/errors`, `github.com/redis/go-redis/v9`.
- Used by: `cmd/core` (runtime validation and invite-email worker wiring), `internal/membership` (`InviteEmailTemplate`, `InviteEmailSource`).

## Run & test
```bash
cd backend-core
go test ./internal/platform/mailer/... -count=1
```

## Conventions
- Adding a new provider (for example SendGrid or SES) requires one new subpackage under `internal/platform/mailer/<provider>` and one `Provider` entry in `DefaultRegistry` (`factory.go`), with no changes to callers.
- `Message.Validate()` rejects empty fields, invalid addresses, and `\r`/`\n` in `To` or `Subject` before reaching any provider.
- Never log email addresses, subjects, bodies, or raw dependency error text; logs carry `stream`, `target_id`, `outcome`, `error_code`, and `duration_ms` (`request_id` comes from context).
- Mail stays off until the selected provider is configured (`mailer.Enabled`); for SMTP that means `CORE_SMTP_HOST` and `CORE_SMTP_FROM` are both set (`smtp.Configured`).

## Common failures
- Startup fails with `CORE_MAIL_PROVIDER ... unknown CORE_MAIL_PROVIDER` → set `CORE_MAIL_PROVIDER=smtp` (or omit it to use `config.yaml`'s default).
- Invites show `not_configured` → `CORE_SMTP_HOST`/`CORE_SMTP_FROM` unset → set them in `deploy/core/.env` and restart core and the worker.
