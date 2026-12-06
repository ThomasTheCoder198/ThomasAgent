# mailmsg

## Purpose
The provider-neutral email `Message` and its validation. It is a leaf package (imports only `internal/errors`) so the `mailer` registry and each provider subpackage share one type without an import cycle; `mailer.Message` is an alias of it.

## Entry points
- `mailmsg.Message{To, Subject, Text, HTML}`
- `(Message).Validate()` — rejects empty fields, an unparsable recipient, and CR/LF in `To` or `Subject` (header injection). Returns `INTERNAL_ERROR` with cause `ErrMailMessageInvalid`.

## Dependencies
- Uses: `internal/errors`.
- Used by: `internal/platform/mailer`, `internal/platform/mailer/smtp`.

## Run & test
```bash
cd backend-core
go test ./internal/platform/mailer/mailmsg/... -count=1
```

## Conventions
- Keep it free of provider and transport code; anything beyond the message belongs in `mailer` or a provider.

## Common failures
- `ErrMailMessageInvalid` on send → the caller built a message with a missing field, a bad address or a line break in a header value.
