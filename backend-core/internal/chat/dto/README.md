# Chat dto

## Purpose
The JSON shapes of the chat and steer HTTP endpoints: `ChatRequest`, `RunStopAccepted`, `SteerRequest` and `SteerAccepted` (`contracts/openapi/core.v1.yaml`). It
validates the shape of the browser's body and turns it into `model.ChatRequest`; it holds no business rule.

## Entry points
- `ChatRequest.ToModel(userID, lang)` — called by the chat controller; keeps only the text of a user message and stores it as
  plain text parts, so client JSON never reaches the database verbatim.
- `RunStopAccepted` — the `data` of the stop response.
- `SteerRequest{text}` / `SteerAccepted{queued}` (`steer.go`) — the steer body and the `data` of its 202; the text's rules (trim, non-empty, rune limit) live in `SteerService`.

## Dependencies
- Uses: `chat/model`, `internal/errors`.
- Used by: `chat/controller`.

## Run & test
```bash
cd backend-core
go test ./internal/chat/dto -count=1
```

## Conventions
- `UIPart` decodes only `type` and `text`: `httpx.DecodeJSON` rejects unknown fields on the whole body, and a file part carries
  `url` and `mediaType`. Any part that is not text is `VALIDATION_FAILED` until attachments (M5).
- `id` (the conversation) must be a non-nil UUID for both triggers: a body without it decodes to the nil UUID and answers
  `VALIDATION_FAILED` with field `id` `REQUIRED`, so no conversation can ever be created with the nil id.
- A regenerate request needs only `id` and `messageId`; its `message` (the AI SDK sends the last user message) is ignored.
- Tenant never appears here: it comes from the request context (rule 11).

## Common failures
- `VALIDATION_FAILED` on `message.parts` for a normal send → the client sent a non-text part (for example a file) → send text only.
