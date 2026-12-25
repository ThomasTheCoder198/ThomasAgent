# Widget controller

`FrameController` / `NewFrameController(reader, fs, logger)` serves the escaped
HTML frame, loader and manifest-listed frame JS/CSS on the widget listener only.
Frames always emit the R11 CSP (stored allowlist in frame-ancestors, or 'none'),
no-store, nosniff and no-referrer, including denied/missing frames. A refused
parent gets minimal 403 HTML; an unknown/disabled key gets 404. There is no inline
script. Built assets are read once at construction, with 300-second loader caching
and immutable hashed frame caching. An incomplete build logs once and serves 503.
Tests inject fstest.MapFS; local builds need `task widget:build` for real assets.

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

## Public routes (M7 7.3-1)
`PublicWidgetController` / `NewPublicWidgetController(service, clientIPResolver, maxBodyBytes)` (`public_widget_controller.go`): `HandleConfig`, `HandleCreateSession`, `HandleSetIdentity`, `HandleEraseVisitor`. The visitor of the token routes is the one in the verified claims, never in the body (`visitorId` in a PATCH body is an unknown field, 400). A 429 sets `Retry-After` from `details.retryAfterSeconds`. The client IP comes from the shared trusted-proxy resolver.

## Paging
`GET …/widget/visitors` and `…/visitors/{id}/conversations` take `cursor` + `limit` and answer the standard `{data: [...], meta.page}` envelope (they used to answer `{data: {items, nextCursor}}`). `NewVisitorController` takes three `pagination.Limits`: the operator's lists, a transcript's messages and the visitor's own conversation list.


## FB-1b collections
Public history routes: `/public/v1/widgets/{key}/conversations`, `.../{id}`, and `.../{id}/messages`. The existing `VisitorController` uses signed claims through `VisitorAuth`, with separate typed conversation limits for messages. Operator `.../conversations/{id}/messages` preserves full stored visibility.


Public conversation lists use CORE_WIDGET_CONVERSATIONS_LIST_LIMIT as both default and maximum through the shared pagination helper (20 by default); operator and message paging keep their existing limits.

## Public chat (M7 7.4-1)
`PublicChatController` / `NewPublicChatController(service, clientIPResolver, httpConfig, maxBodyBytes)` (`public_chat_controller.go`): `HandleChat` (`POST …/chat`: JSON errors until the run begins, then the shared `chat/controller.RunStreamer`, with `X-Conversation-Id`) and `HandleStop` (`POST …/runs/{runId}/stop`, 204; another visitor's run is 404). The chat route is registered outside the request-duration limit, behind `TraceRequests` (channel attribute `thomas.channel=widget`) and `VisitorAuth`. A 429 sets `Retry-After`.

## Live filter and source preview (M7 7.4-2)
`HandleChat` passes `model.FilterFrame` (bound to the widget's citation visibility from `Begin`) to `RunStreamer.Stream`, so the live SSE carries only R9 parts, exactly what stored history shows. `VisitorController.HandlePublicSourcePreview` serves `GET …/conversations/{id}/sources/{n}/preview`: `n` must be a positive integer (else 404), then `VisitorService.PublicSourcePreview`; the body is `dto.SourcePreviewResponse` (`fileId`, `version`, `pageCount`, `blocks`, `highlightedBlockIds`).

`WidgetController.HandlePutWidget` creates or edits. The route label is `widget.update`; when the agent has no widget yet the controller also requires `widget.create` (`membermiddleware.PrincipalFromContext`; the admin and a holder of `widget.create` skip the lookup, and no principal is `FORBIDDEN`).
