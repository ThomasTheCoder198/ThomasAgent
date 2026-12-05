# Chat controller

## Purpose
The HTTP layer of a chat run: `POST /api/v1/orgs/{orgId}/chat` (JSON errors until the run has begun, then the AI SDK
UI Message Stream v1 over SSE), `POST /api/v1/orgs/{orgId}/runs/{runId}/stop` and `POST …/runs/{runId}/steer`. It decodes,
calls `ChatService` or `SteerService` and writes; it never runs a model, reads a repository or builds a message. The run executes in `core worker`.

## Entry points
- `ChatController.HandleChat` (`chat_controller.go`): decode `dto.ChatRequest` (body read bounded, see Conventions) → `ToModel` → `ChatService.Begin` →
  `httpx.NewEventStream` → `ChatService.Follow` encoding each event with `uistream.Encoder` → `[DONE]`.
- `ChatController.HandleStopRun`: idempotent `202 {runId, status}`; a malformed id and a run the caller cannot see are 404.
- `SteerController.HandleSteer` (`steer_controller.go`): decode `dto.SteerRequest` → `SteerService.Steer` → `202 {queued: true}`.
  A malformed run id is 404 (as on stop); a run that is missing, another org's or user's, or finished is `RUN_NOT_ACTIVE`
  (409), the same answer for all of them (Q8); `STEER_QUEUE_FULL` is 429.
- Routes (`cmd/core/routes.go`): chat sits **outside** `LimitRequestDuration` (its lifetime is the run deadline) but behind
  the same session, CSRF and `RequireOrg` as every org route; stop and steer are normal JSON routes under the org group (steer keeps `LimitRequestDuration`: it is a short call, so it
  needs no body-read deadline of its own).

## Dependencies
- Uses: `chat/service` (`ChatService`, `SteerService`), `chat/dto`, `chat/uistream`, `auth/middleware` (user from ctx), `platform/httpx`
  (`DecodeJSON`, `NewEventStream`, `Respond`), `platform/requestid`.
- Used by: `cmd/core` (`ControllerContainer.ChatController`, `.SteerController`).

## Run & test
```bash
cd backend-core
go test ./internal/chat/controller -count=1                                  # fake ChatService
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestChatHTTP_ -p 1 -count=1   # real route, worker, Redis, Postgres
```
On Windows set `DOCKER_HOST=npipe:////./pipe/docker_engine` and `TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=//var/run/docker.sock`.

## Conventions
- Every failure found before the run begins is a plain JSON error with its catalog status (index R5); `X-Request-Id` is on
  the response before any byte of the stream (the router middleware sets it), and it is the run's request id everywhere.
- The route is outside `LimitRequestDuration`, so the body read gets its own bound: `http.ResponseController.SetReadDeadline`
  of `CORE_HTTP_REQUEST_TIMEOUT` (the bound every other JSON route has) around `DecodeJSON`, lifted once the body is read so
  the stream is never cut by it. A client that trickles the body past it gets the decoder's usual `VALIDATION_FAILED`
  (field `body`, cause = the i/o timeout, logged once) and no conversation or run row; the catalog has no 408 code.
- The `x-vercel-ai-ui-message-stream` header is set only for a stream that opens: `NewEventStream` commits headers, so a
  failed open deletes it again before the JSON error is written (and stops the run nobody can read).
- After 200 a failure is an `error` part: `errorText` is the catalog code and `requestId` the request's id (W9). The part
  is the worker's own terminal event when it arrived, else `RelayEnd`'s truthful ending from the run row.
- The stream always ends with `[DONE]`, also after an `error` part.
- A client that leaves while the run is still running stops it (the AI SDK `stop()` aborts the fetch); `ChatService` does
  that, the controller only returns when `Follow` does.
- The relay never blocks the run: events live in Redis, so a stalled client costs only its own connection.

## Common failures
- The client sees a cut stream at ~30 s behind Next → the rewrite's `proxyTimeout` (`frontend/next.config.ts`) or the
  15 s heartbeat (`CORE_HTTP_EVENT_STREAM_HEARTBEAT`) is missing.
- `RUN_STREAM_INCOMPLETE` right after a normal answer → the terminal event reached Redis after the relay's last read, or
  Redis dropped it → the client refetches the conversation and shows the stored answer; search the run's `request_id`.
- `RUN_INTERRUPTED` with no worker log → no `core worker` consumed `chat.runs` → check worker readiness and the stream.
- The chat route answers `RUN_ALREADY_ACTIVE` after a crash → the conversation still has a running row → it is freed at
  `deadline_at + CORE_CHAT_FINISH_TIMEOUT` by the next `BeginRun` (R6).

## Shared stream writer (M7 7.4-1)
`RunStreamer` / `NewRunStreamer(chat, httpConfig)` (`run_stream.go`) opens the SSE response, relays a started run through `uistream.Encoder` and ends with `[DONE]`; `DecodeBoundedBody` is the body read with the plain request timeout. `ChatController` and the widget's `PublicChatController` both use them, so the app and the public route can never frame a stream differently. `Stream(ctx, started, headers)` sets extra response headers (the widget route sends `X-Conversation-Id`) before the status is committed and takes them back when the open fails. `RunFollower` is the consumer-declared port (`Follow`, `Stop`).

`Stream(ctx, started, headers, filters...)` takes optional `FrameFilter`s applied to every encoded chunk before it is sent (false drops it); the widget route uses one to send a visitor only R9 parts, and `HandleChat` uses `costmask.StripFrame` for a member without `usage.read`, which removes `costUsd` from the `data-usage` chunk (RBAC D12). `[DONE]` is written by the streamer itself, outside the filters.
