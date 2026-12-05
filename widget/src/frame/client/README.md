# Widget chat client

## Purpose

Provide the public widget's hand-written UI Message Stream transport without React
or the AI SDK. The frame UI consumes a small `ChatClient` interface.

## Entry points

- `chat-client.ts`: `createChatClient(api)`, send/stop/load, state snapshots and
  subscriptions; delayed recovery through stored conversation reads.
- `sse.ts`: incremental SSE framing over native streams, with a decoder fallback.
- `api.ts`: bearer-only fetch, one 401 refresh, catalog error messages and request IDs.
- `session.ts`: `readFrameMeta`, credential storage fallback, session issuance (each `createSession`
  draws one in-memory `pageSessionId` with `crypto.randomUUID()` and sends it on every issue, so a
  reload starts a new core page session and a token refresh keeps this one) and
  token refresh scheduling. Call `dispose()` to stop the refresh timer.

## Dependencies

Uses browser fetch/streams/storage and generated public API types/error constants.
Core owns authorization and the R9 filter. Stored and live parts expose text,
sources and reduced tool states; status labels remain transient. No resume route
or cookie authentication is used.

## Run & test

From the repository root: `task widget:test`, `task widget:lint`, `task widget:build`.
Focused tests: `cd widget && bun run test test/chat-client.test.ts`.

## Conventions

Pass the key and parent origin from the server's frame meta. Fetch and storage can
be injected for tests. Keep tokens and credentials out of logs. Refresh is shared
between concurrent requests. Failed background refresh is retried by the next
request rather than an unbounded timer retry loop. A new visitor's conversation is
matched by message ID when the stream carries no conversation ID.

## Common failures

Blocked third-party storage creates a new visitor on the next frame load. A
truncated stream keeps its partial reply marked `interrupted` until the delayed
stored read replaces it. Unknown error codes show a generic localized message.

## FB-1b collections

`WidgetApi.page` reads the standard page cursor. Conversation load requests `/conversations/{id}/messages` once and reverses the newest page for display. Recovery walks paged conversation summaries and matches recent message ids. Tokens remain in request headers; no operator endpoints are used.
