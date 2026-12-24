# Postman tooling

## Purpose

The generated collection includes widget loader/frame/asset contracts on the
separate widget origin; these static responses are JS/CSS/HTML, without cookies.

Produces the generated Postman collection and validates its deterministic scripts and authenticated request order.

## Entry points

- `postprocess.mjs` — processes converter output into the committed collection.
- `postprocess.test.mjs` — Node test runner regression suite.
- `seed-random.mjs` — preloaded into the converter so generated values repeat.
- `committed-collection.test.mjs` — regenerates into a temporary folder and compares with the committed collection.
- `run.mjs` — environment-based programmatic Newman runner; emits a summary without request/response content.
- `run.test.mjs` — runner configuration and execution regressions with a fake Newman adapter.
- `generated-check.test.mjs` — executes the CI generation check against an isolated temporary repository with a newly generated untracked file; uses Git and Bash (Git Bash on Windows), with no staging or commits.
- `thomasagent.postman_collection.json` — generated collection, imported into Postman or executed by Newman.
- `local.postman_environment.json` — local URL and empty owner credential variables.

## Dependencies

- Uses: `../openapi/core.v1.yaml`, Node, openapi-to-postmanv2, and Newman.
- Used by: `task gen`, `task test:contracts`, and `task api-test`.

## Run & test

From `contracts/`:

```bash
npm test
npm run gen:postman
```

From the repository root, against a disposable running core:

```bash
task api-test
```

## Conventions

Never hand-edit the collection; edit the OpenAPI or postprocessor and regenerate.
The public model catalog folders are `LLM providers`, `LLM models`, and `LLM model roles`; their paths remain under `/api/v1`.
The converter's random IDs/responses are removed, and optional generated filters are disabled.
Values the spec gives no example for come from the converter's random source, which `seed-random.mjs` seeds, so generation is repeatable (`committed-collection.test.mjs` fails when the committed file is stale).
`GET /api/v1/auth/google/start` and `.../callback` are browser redirects and skip themselves; `backend-core/tests/integration/google_login_test.go` covers them.
The cookie jar authenticates public requests. Login stores the CSRF token; mutations send it.
Role assignment runs before the in-use deletion checks; `DELETE /api/v1/model-roles/{role}` (204) closes the Lifecycle folder after them, so the guards still see the role assigned; logout runs last.
The org-scoped model-role requests (`/api/v1/orgs/{orgId}/model-roles…`) move to the end of the `Organizations` folder because they read `{{orgId}}`; they carry no expected status (the org is `failed` when ragx is unreachable, `ready` against a dev stack or the collection test's fake ragx).
Run the complete collection against an isolated backend: it assigns `chat.fast`.
The example provider uses a denied loopback HTTP endpoint so connection/sync
checks deterministically return 400 without calling a real external provider.
Positive catalog/sync behavior is covered by LLM provider integration tests.
The `Organizations` folder runs after the model roles, with `POST /api/v1/orgs` first (it saves `orgId`). Organizations cannot be deleted yet, so every run shares
one `API test (shared)` organization (see the leak-free note below). In `TestAPI_GeneratedPostmanCollection` ragx is a
small in-process fake that answers provisioning and the default KB read, so the organization ends `ready` and the Agents folder passes `RequireOrg`; against a dev stack with ragx up it ends `ready` too.
The `Conversations` folder documents the conversation routes (list, get, rename, delete) but `run.mjs` does not run it yet: a conversation exists only after a chat (M2b), so get, rename and delete would read `{{conversationId}}` with nothing to read. M2b's chat request saves it and adds the folder to the run.
The `Chat` folder (after Agents, so `{{orgId}}` exists) runs two requests that never start a run: `POST …/chat` with an unsupported `trigger` (the postprocessor rewrites the OpenAPI example's trigger) expects 400, and `POST …/runs/{runId}/stop` and `GET …/runs/{runId}/inspector` with the example run id that no run has expect 404. The SSE stream itself, Stop mid-stream and regenerate are pinned by `backend-core/tests/integration/chat_http_test.go`, not by Newman.
The `Jobs` folder (after Chat) runs four requests whose status does not depend on ragx: `GET …/jobs/dead-letters` expects 200 (a ragx outage only marks its sources unavailable), `POST …/jobs/dead-letters/replay` with the example `core:chat.runs` source expects 409 (core runs are never replayable), `DELETE …/jobs/dead-letters/core:chat.runs/1-0` expects 404 (no core entry has that id) and `GET …/jobs/ingest-summary` expects 200 from the collection's fake ragx. Replaying and discarding real entries is pinned by `backend-core/tests/integration/jobs_api_test.go`.
The `Apps` folder documents the generic ragx proxy (`/api/v1/orgs/{orgId}/apps/ragx/{path}`) but `run.mjs` does not run it: the proxy is pinned by Go integration tests (`backend-core/tests/integration/appproxy_http_test.go`), not by Newman.
Keep credentials out of committed environments and generated artifacts. See the parent README for environment overrides.

Leak-free runs: the Organizations folder looks up the shared `API test (shared)` organization first (`GET /orgs` saves `orgId`) and the create request skips itself when it exists, so organizations stop piling up (they still cannot be deleted; older `API test <timestamp>` rows remain). After the role clear, `delete model (cleanup)` and `delete provider (cleanup)` remove what the run created.

## Common failures

- Generation changes on each run → random converter metadata was retained → extend deterministic normalization with a regression test.
- Protected request returns unauthorized → cookie/session flow failed → verify login and the active server URL.
- Required query missing → required examples were disabled → preserve the required query in normalization.

Organization DELETE in the shared smoke flow deliberately uses a mismatched confirmation and expects 400, leaving the shared org usable. Successful asynchronous deletion is covered by core integration tests and the real-stack UI run. Required source kind and Composio slug examples are explicit in OpenAPI so repeated generation stays byte-identical.
