# Widget dto

`visitor_dto.go` maps visitors and conversations to list items (the page envelope is `httpx.RespondPage`) and transcripts to conversation dates/title plus messages with verbatim parts and metadata. Visitor names/emails are optional; credentials and their hashes never enter a DTO.

## Purpose
JSON request and response types of the operator widget API and their conversion to and from `widget/model`.

## Entry points
- `WidgetRequest.ToInput` (`widget_dto.go`); `WidgetResponse` / `NewWidgetResponse` (an empty allowlist is `[]`, never `null`); `DeleteWidgetResponse`.

## Dependencies
- Uses: `widget/model`, `github.com/google/uuid`
- Used by: `widget/controller`

## Run & test
```bash
cd backend-core
go build ./internal/widget/dto
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestWidgetAPI -count=1 -p 1
```

## Conventions
DTOs carry no tenant id. Shapes follow `contracts/openapi/core.v1.yaml` (`Widget`, `WidgetInput`).

## Public DTOs (M7 7.3-1)
`public_dto.go`: `PublicConfigResponse` (the visitor subset: `agentName`, `greeting`, `accentColor`, `locale`, `identityForm`, `citationVisibility`), `SessionRequest`, `SessionResponse` (`credential` only for a new visitor), `IdentityRequest`.


Public transcripts use the shared model FilterPart projection, including snippet/viewer locators and reduced tool state; only runId survives message metadata. Operator responses remain verbatim.

`chat_dto.go`: `ChatRequest{conversationId?, message}` of the public chat route (no widget, Agent, visitor, tenant or model field; unknown fields are refused); `UserMessage` reuses the app's `chat/dto` parsing, so a user message is stored the same way on both channels.
