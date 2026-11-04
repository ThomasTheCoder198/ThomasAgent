# Widget controller

`VisitorController` / `NewVisitorController` handles `GET .../widget/visitors?cursor=`, `GET .../visitors/{visitorId}/conversations`, `GET .../conversations/{conversationId}` and `DELETE .../visitors/{visitorId}`. It runs behind the existing session, CSRF, tenant and HTTP observability middleware. Services enforce ownership and return named not-found errors.

## Purpose
HTTP handlers of the operator widget API: read the request, call one service, write a DTO.

## Entry points
- `WidgetController` / `NewWidgetController` (`widget_controller.go`): `HandleGetWidget`, `HandlePutWidget`, `HandleRotateKey`, `HandleDeleteWidget`.

## Dependencies
- Uses: `widget/service`, `widget/dto`, `platform/httpx`, named catalog errors
- Used by: `cmd/core`

## Run & test
```bash
cd backend-core
go test ./internal/widget/controller -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestWidgetAPI -count=1 -p 1
```

## Conventions
A malformed agent id is `AGENT_NOT_FOUND` on PUT and `WIDGET_NOT_FOUND` on the other routes. Bodies go through `httpx.DecodeJSON` (unknown fields refused, size capped). DELETE answers 200 with `removedConversations`.
