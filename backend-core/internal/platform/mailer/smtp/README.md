# SMTP mailer

## Purpose
Delivers one plain-text plus HTML email over SMTP with mandatory STARTTLS. It owns the RFC 5322 `multipart/alternative` MIME encoding, wire conversation, TLS policy and SMTP reply classification.

## Entry points
- `smtp.NewSMTPMailer(cfg config.MailConfig, opts ...Option) (*SMTPMailer, error)` — invoked by `mailer.New` when `CORE_MAIL_PROVIDER=smtp`.
- `(*SMTPMailer).Send(ctx, mailmsg.Message) error` — sends one message; it satisfies `mailer.Mailer` because `mailer.Message` aliases `mailmsg.Message`, and `mailer.New` wraps it so `Validate()` runs first.

## Dependencies
- Uses: `internal/platform/config` (`CORE_SMTP_*`), `internal/platform/mailer/mailmsg`, `internal/errors`, stdlib `net/smtp`.
- Used by: `internal/platform/mailer` (provider registry).

## Run & test
```bash
cd backend-core
go test ./internal/platform/mailer/smtp/... -count=1
```

## Conventions
- **STARTTLS is required.** The only exception is a host listed in `CORE_SMTP_DEV_PLAINTEXT_HOSTS` (a local catcher such as Mailpit). A server without STARTTLS fails with `ErrMailTLSRequired`; there is never a silent plaintext fallback, and a bad certificate is a final error.
- **Classification:** a 4xx reply is final (`INTERNAL_ERROR`, cause `ErrMailRejected`); a 5xx reply, a timeout, a reset or a DNS failure is retryable (`DEPENDENCY_TIMEOUT`). Reply text is dropped because it can echo the recipient.
- One deadline (`CORE_SMTP_TIMEOUT`, or the context's if sooner) covers dial, TLS and delivery.
- Never log the address, subject or body. `CORE_SMTP_PASSWORD` lives in `.env` only.

## Common failures
- `email_status=failed` with cause `ErrMailTLSRequired` → the relay offers no STARTTLS → use a relay with STARTTLS (dev catcher: list its host in `CORE_SMTP_DEV_PLAINTEXT_HOSTS`).
