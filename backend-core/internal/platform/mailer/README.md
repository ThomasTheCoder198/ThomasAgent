# Mailer

## Purpose
Sends one plain-text plus HTML email over SMTP. It owns the wire protocol, TLS policy and error classification; it knows nothing about invitations, templates or retries (callers retry with `internal/platform/retry`).

## Entry points
- `mailer.Mailer` (`Send(ctx, Message) error`), the interface consumers depend on.
- `mailer.NewSMTPMailer(config.MailConfig)` builds the SMTP implementation; `cmd/core/invite_email.go` wires it into the worker.
- `Message{To, Subject, Text, HTML}`; `render` builds a `multipart/alternative` body with quoted-printable parts. A line break in the address or subject is refused, so a value cannot smuggle in a header.

## Dependencies
- Uses: `internal/platform/config` (`CORE_SMTP_*`), `internal/errors`, stdlib `net/smtp`.
- Used by: `cmd/core` (invite email consumer).

## Run & test
```bash
cd backend-core
go test ./internal/platform/mailer/... -count=1
```

## Conventions
- **STARTTLS is required.** The only exception is a host listed in `CORE_SMTP_DEV_PLAINTEXT_HOSTS` (a local catcher such as Mailpit). A server without STARTTLS fails with `ErrMailTLSRequired`; there is never a silent plaintext fallback, and a bad certificate is a final error.
- **Classification:** a 4xx reply is final (`INTERNAL_ERROR`, cause `ErrMailRejected`); a 5xx reply, a timeout, a reset or a DNS failure is retryable (`DEPENDENCY_TIMEOUT`). Reply text is dropped because it can echo the recipient.
- One deadline (`CORE_SMTP_TIMEOUT`, or the context's if sooner) covers dial, TLS and delivery.
- Never log the address, subject or body. `CORE_SMTP_PASSWORD` lives in `.env` only.
- Mail is off until `CORE_SMTP_HOST` and `CORE_SMTP_FROM` are both set.

## Common failures
- Invites show `not_configured` → `CORE_SMTP_HOST`/`CORE_SMTP_FROM` unset → set them in `deploy/core/.env` and restart core and the worker.
- `email_status=failed` with cause `ErrMailTLSRequired` → the relay offers no STARTTLS → use a relay with STARTTLS (dev catcher: list its host in `CORE_SMTP_DEV_PLAINTEXT_HOSTS`).
