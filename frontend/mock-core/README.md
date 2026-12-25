# mock-core

## Purpose

A local fake of Go core so the web shell and chat surface can be built and reviewed before M2 ships.
It speaks core's real wire format: the `{ data, meta }` / `{ error }` envelopes, catalog error codes and
messages from `contracts/errors.yaml`, the `thomas_session` + `thomas_csrf` cookies with CSRF checks on
unsafe methods, and the AI SDK UI Message Stream (`x-vercel-ai-ui-message-stream: v1`) for chat.
All content it serves is **synthetic**.

Error responses echo a valid `X-Request-Id` in both the header and `error.requestId`; missing or invalid IDs are replaced.

## Entry points

- `registry.ts`: provider create/edit and Test, catalog Sync, and manual `POST /models` using generated `ModelInput`. The synthetic hostname `no-catalog.example` returns `LLM_PROVIDER_SYNC_UNSUPPORTED` for Test/Sync so UI tests can exercise the manual path. Manual additions validate model IDs/numbers, preserve unknown prices and context, and appear in provider-filtered model pickers. No outbound provider calls occur.

- `chat/external-sources.ts`: `[mock:external-sources]` streams MCP followed by Composio; `[mock:composio-unavailable]`
  emits the real `line: "composio"`, `source: "Composio"`, unprefixed meta-tool name and `{label,key}` warning.
  Composio contributes one source and eligible meta-tool counts to the shared Agent tool-sources endpoint.
  `chat/external-sources.test.ts` checks the wire metadata, tool order and exact core unavailable notice.

- `composio.ts`: org-scoped GET/PUT/DELETE settings (PUT takes the toolkit list only: the key is the platform's), POST refresh, GET accounts; generated DTOs and OD-2 defaults. Toolkit updates do not preload tools. `POST /__mock/composio-reset?orgId=...` resets one org; `&status=unavailable|rejected` seeds failures; `&status=pending|active` simulates a GitHub account before/after connection for widget refresh tests. Mock core fixtures only, with no Composio service, credentials or outbound calls.

- `chat/mcp.ts`: `[mock:mcp]` streams a blue MCP get-time station; `[mock:mcp-unavailable]` streams an
  `MCP_UNAVAILABLE` tool error and a `data-status` with exactly `{label, key}`: a localized Vietnamese label
  containing `Notes MCP`, and machine key `mcp_unavailable`. Both persist through the normal chat handler.
  Chat SSE declares UTF-8 explicitly so response inspectors preserve localized labels too.
  `agent-tool-sources.ts` accepts Apps and MCP sources and counts only eligible MCP tools (not off/review/missing).
  Composio settings and meta tools use the synthetic routes above.

- `chat/widgets.ts`: `[mock:widgets]` streams table, cards, file, bar/line charts, invalid/unknown summaries,
  and Composio connect widgets (live countdown, expired, unsafe URL) through the normal chat handler.
  Synthetic fixtures only; no provider calls or external authentication.
  `[mock:connect-refresh]` streams two MCP_TOOL_FAILED stations (Composio and MCP) and one connect widget;
  the scoped pending/active fixture flips accounts without sending another chat message.

- `mcp.ts`: synthetic org-scoped MCP create/list/read/delete, PUT secret, test, refresh and OAuth start. New servers are unknown; unset credentials test as auth_required; `unreachable.example` tests as unreachable; others test as ok. First refresh discovers two tools; second refresh changes search_notes (needsReview) and retains add_note as missing. Tool PATCH review/policy clears review. `POST /__mock/reset?mcp=1&prefix=<project>` resets that project's slugs only. Secrets are never retained or returned. OAuth start supplies a synthetic authorization URL, without an external auth server.

- `mcp-keys.ts`: an Agent's MCP server keys (`GET|POST …/agents/{id}/mcp-keys`, `PATCH …/{keyId}`, `POST …/{keyId}/revoke`), in memory per org and Agent, seeded with an active, an expiring, an expired and a revoked key. The secret (`mcp_` + 32 base62) is returned only by create. Core's bounds apply (name 1..80, rate 1..600, cap above zero, future expiry); a duplicate live name is `MCP_KEY_NAME_CONFLICT`, 20 live keys `MCP_KEY_LIMIT_REACHED`. `POST /__mock/mcp-keys?mode=ok|disabled|error|empty|many` clears the keys and switches the state (`disabled` = listener off, create answers `MCP_SERVER_DISABLED`; `error` = list answers 500; `many` = 17 keys for the Pager); the full reset restores `ok`.
- `tools.ts` — synthetic Custom App list/upload/detail/activation/deletion, tool PATCH, public signing keys and empty call history. Its small YAML fixture reader covers scalar/block manifests used by Tools E2E; production validation remains in core. Full reset clears Apps; parallel browser projects use distinct slugs.

- `attachments.ts` — core's chat attachment routes (M5 5.2): presign (`UNSUPPORTED_MEDIA_TYPE`, `VALIDATION_FAILED` `sizeBytes`, `ATTACHMENT_LIMIT_REACHED` `scope=conversation` from `contracts/chat-attachment.json`), confirm (needs the object in the fake bucket `chat-attachments`), get, list, delete, image (the stored bytes) and content (canned Markdown for xlsx/pdf/docx/pptx, the file's own text for txt/md/csv/html; `*large*` has none, `*truncated*` is cut), save-to-kb (copies into the conversation Agent's KB through `knowledge-bases.ts` `copyIntoKb`, sha256 dedup). A confirmed file reads `processing` for 2.5 s (times `MOCK_CORE_SPEED`), then `ready`; names steer it: `*slow*` a minute, `*unreadable*` fails `INGEST_NO_TEXT`, `*large*` is `indexed`, images `image`, PDF/DOCX/PPTX 3 pages. `chat/attachments.ts` resolves file parts at send (`ATTACHMENT_NOT_FOUND`, `ATTACHMENT_NOT_READY`; `[mock:no-vision]` with an image → `ATTACHMENT_VISION_UNAVAILABLE`) and answers a message with files by citing page 1 as `[1]` (`source-document` with `attachmentId`, empty `kbId`, `snippet`).
- `google.ts` — core's Google routes (M5 5.4): connection, OAuth start (to `/__mock/google/consent`, which connects and redirects to the web's `/google/connected?status=connected`; `?deny=1` fails with `GOOGLE_OAUTH_FAILED`), disconnect, Picker config, KB sources (add: a Drive id containing `slides` → `GOOGLE_FILE_NOT_SUPPORTED`, a duplicate → `KB_SOURCE_CONFLICT`; new or re-synced sources read `syncing` for two list calls; sync answers 202 with no body). The demo org starts connected with three sources on its default KB. `POST /__mock/google?orgId=&status=connected|revoked|none&configured=0|1` sets a state for checks.
- `server.ts` — `node:http` router; run with `npm run mock-core` (Node 24 strips the TypeScript types).
- `auth.ts` — login / me / logout, in-memory sessions. `/auth/me` answers `{user, kind, memberships}`. `GET /__mock/as?as=member|admin[&preset=chat_only|content_editor|org_admin][&next=<web url>]` (open it on the fake core's port, e.g. `http://localhost:8787/__mock/as?as=member&preset=chat_only&next=http://localhost:3000/chat`) signs in without a password and sets the `thomas_mock_as` cookie (cookies ignore ports, so the web forwards it): the member belongs to the demo org only, with the preset's codes. A password login switches back to the owner.
- `permissions.ts` — core's route labels for the routes the web uses, applied after the session guard: a member gets `NOT_FOUND` for an org they are not in, `FORBIDDEN` for a missing code or a platform route (providers, models, roles, budget, usage, org create/patch); an unlabeled org route is refused. The owner passes everywhere.
- `members.ts` — `GET|POST …/orgs/{orgId}/members`, `PATCH|DELETE …/members/{id}`, `POST …/members/{id}/resend` in the OpenAPI shapes: permissions normalized with `lib/permissions/set.ts` (unknown code → `VALIDATION_FAILED` on `permissions`), `MEMBER_ALREADY_EXISTS`, `MEMBER_IS_PLATFORM_ADMIN` (the owner email), `MEMBER_NOT_FOUND`, a member cannot grant codes they lack (`FORBIDDEN`), `q`/`status` filters, paged. The demo org seeds one active, one invited and one expired member; the full reset restores them. `GET /orgs` lists only a member's own orgs.
- `catalog.ts` — providers, models and role assignments (platform and per org) in the documented M0.2 shapes; four models (two chat, one decision-only Jev, one with unknown capabilities) so Settings shows every case. Mutable; `resetCatalog()` restores the seed.
- `registry.ts` — the Settings routes: `GET /models` (honours `capability` and `providerId`), `PATCH /models/{id}` (capabilities; `LLM_MODEL_CAPABILITY_MISMATCH` when a pinned role would break), `POST /models/{id}/test` (`{ok, latencyMs: 412}`, or `LLM_MODEL_NOT_FOUND`), providers (`GET|POST /providers`, `PATCH|DELETE /providers/{id}`: a missing address is `VALIDATION_FAILED` `baseUrl`/`REQUIRED`, a duplicate name `LLM_NAME_TAKEN`, a provider whose model a role uses `LLM_MODEL_IN_USE`; `POST /providers/{id}/sync`), and roles (`PUT|DELETE /model-roles/{role}` and `/orgs/{orgId}/model-roles/{role}`, role checked against the model's capabilities; org list resolves override, platform, then the decision fallback to `chat.fast`).
- `conversations.ts` — in-memory conversation store per org (seeded on first read, bound to the org's first Agent); the seeded refund conversation is replayed from the same script the live chat streams. `ConversationDetail` carries `lastRun` (`RunSummary`). `DELETE …/conversations/:id` answers 204 for the creator, the admin or a `conversations.delete` holder (else `FORBIDDEN`; unknown id `CONVERSATION_NOT_FOUND`).
- `chat/` — `POST /api/v1/orgs/{orgId}/chat` (a new conversation needs `agentId` of one of the org's Agents, else `AGENT_NOT_FOUND`) `POST /api/v1/orgs/{orgId}/runs/{runId}/stop` (idempotent `202 {runId, status}` for the run's org and user, with core's `X-Request-Id` echo; a run another tab already resumed or finished answers 202 with `resumed`/`completed`, never an error; an unknown or foreign run is `NOT_FOUND`, like core) and `POST …/runs/{runId}/steer` (`202 {queued}` while the run runs, `RUN_NOT_ACTIVE` otherwise, `VALIDATION_FAILED` for empty or too long text, `STEER_QUEUE_FULL` after five waiting texts): phase one (a silent pause, then reasoning → KB search → pause → read → pause → reasoning → sources → answer + `data-citations` flag → Linear approval request), phase two after the owner approves or denies. Phase one ends parked: the run is `awaiting_approval` and the stored message keeps its `approval-requested` part, so a reload shows the sign. A decision is a continuation in core's shape (`start` with the same `messageId`, then `tool-approval-response`, then `tool-output-available` or `tool-output-denied`, then the closing text) run as a new run (the parked one becomes `resumed`); a decision on an approval that is no longer open answers `TOOL_APPROVAL_CLOSED` (409) and an unknown one `TOOL_APPROVAL_NOT_FOUND` (404). A new user message supersedes every pending approval, and Stop on a parked run cancels it and closes the approvals as `stopped`. the pauses (`pacing.firstChunk`, `pacing.betweenStations`, 900 ms) leave the chat's thinking row visible long enough for e2e; `kb_*` outputs are ragx's real shapes (`KbSearchOutput`, `KbReadSectionOutput`), sources are `S1…S5`, and queued steers are emitted as `data-steer` parts between stations. A question containing `[mock:error]` ends in a streamed `error` part (`RUN_DEADLINE_EXCEEDED`, run `failed`); one containing `[mock:compact]` starts with a `data-compaction` part; one containing `[mock:regenerate]` follows the flagged answer with a `data-citation-regenerated` part (`chat/scenarios.ts`; real core has no markers).
- `budget.ts` — also the org routes `GET|PUT /api/v1/orgs/{orgId}/budget` and `POST /api/v1/orgs/{orgId}/budget/raise-today` (M6 6.2-5; per-org in-memory caps, `null` = no org cap, both keys required, org spend fixed at `$0.4321`; cleared by `?budget=1`). `GET|PUT /api/v1/budget` and `POST /api/v1/budget/raise-today` (platform routes, in memory): seeds `$5/day`, `$0.50/run` and today's spend `$1.2345`; validation is core's (`0 < cap <= 1000`, a raise must beat the effective cap, else `VALIDATION_FAILED` on `dailyUsd`). `POST /__mock/reset?budget=1` restores it (the unscoped reset leaves it alone, because the budget spec runs beside others). A chat question containing `[mock:budget-daily]` spends today's budget up once per reset, so that send and every later send that carries the marker is refused with `BUDGET_DAILY_EXCEEDED` (HTTP 402, `details` spent, limit, reset time) until the cap is raised (messages without the marker are never refused, because specs share this fake and run in parallel; the Budget guard row does show the spend past the cap meanwhile); one containing `[mock:run-cap]` streams a reasoning step, a `kb_search` station and its sources, then a `RUN_BUDGET_EXCEEDED` error part with no answer text (run `failed`), like a real run stopped after a tool-only step. The refusal is checked before anything is stored, like core.
- `usage.ts` — `GET /api/v1/usage?from=&to=&orgId=`: deterministic synthetic cost by day, model, role and tool; core's range rules (both bounds or neither, RFC 3339, at most 92 days, default 30 days); the demo org gets 60% of the platform, an unknown org all zeros. A model with no price shows cost 0 beside its calls, and `unpricedCalls` is 3, so the UI's "chưa rõ chi phí" caveat is reachable.
- `inspector.ts` — `GET /api/v1/orgs/{orgId}/runs/{runId}/inspector` for any run id the scripted chat hands out (`R-0142` is the seeded one; an id that is not `R-dddd`, or an unknown org, is `NOT_FOUND`). The standard run has eight priced steps with detail and Phoenix links (`MOCK_CORE_PHOENIX_URL`, default `http://localhost:16006`, empty = no links) on the KB tools; a question containing `[mock:unpriced]` adds a rewrite step and a model call with no price (`costSource` `unknown`, `unpricedCalls` 1); `R-0001` is a pre-M4 run with no detail, cost or link. Data lives in `fixtures/inspector.ts`.
- `jobs.ts` — the org Jobs API (`GET .../jobs/dead-letters`, `POST .../replay`, `DELETE .../dead-letters/{source}/{entryId}`, `GET .../ingest-summary`), in memory: the demo org (and any org named `...!down`) starts with one core chat run (replay is 409 `DEAD_LETTER_NOT_REPLAYABLE`), two failed ingests and one failed KB cleanup (`fixtures/dead-letters.ts`); other orgs list none. An org whose name ends in `!down` has its ragx down: both ragx sources are `unavailable` with a request id (still HTTP 200), a mutation on a ragx entry and the ingest summary answer 503 `INTERNAL_ERROR`. A replay or discard of an entry that is gone is 404 `DEAD_LETTER_NOT_FOUND`. `POST /__mock/reset?jobs=1` restores it (the Jobs spec runs beside others).
- `agents.ts` — `GET|POST /api/v1/orgs/{orgId}/agents`, `GET|PATCH|DELETE /api/v1/orgs/{orgId}/agents/{id}` (in-memory, per org; three seeded Agents bound to the org's KBs by index, with ids that stay the same across a reset). The KB name is read from the org's KBs at read time and `kbMissing` is set when the KB is gone. A KB the org does not have → `AGENT_KB_INVALID`, a duplicate name → `CONFLICT`.
- `orgs.ts` — `GET|POST /api/v1/orgs`, `GET|PATCH /api/v1/orgs/{id}`, `POST /api/v1/orgs/{id}/provision`, in memory and synchronous like core: create answers 201 `ready` at once (a name ending `!fail` answers 201 `failed` with `RAGX_UNAVAILABLE`; one ending `!role` answers 201 `failed` with `LLM_ROLE_NOT_ASSIGNED`, and Retry then succeeds; one ending `!down` stays `ready` but every ragx proxy route answers 503 with body `INTERNAL_ERROR` + requestId, like core with ragx down); a duplicate name (ignoring case) → 409 `CONFLICT` with `details.fields`; PATCH only changes the row; provision answers 200 `ready`. Seeds **Công ty Demo** (ready), **Beta** (failed, `LLM_ROLE_NOT_ASSIGNED`) and **Gamma** (a stuck `pending`). Exports `findOrg(id)` for the Knowledge Base proxy routes.
- `knowledge-bases.ts` — core's app proxy to ragx, `/api/v1/orgs/{orgId}/apps/ragx/<ragx path>` for GET, HEAD, POST, PUT, PATCH and DELETE, dispatched like ragx would: KBs (`GET|POST knowledge-bases`, `GET|PATCH|DELETE knowledge-bases/{kb}`; deleting the default KB is `CONFLICT`, deletes answer **204**), files (`GET .../files?cursor&limit`, `POST .../files/{id}/retry`, `DELETE .../files/{id}`), raw `GET .../files/{id}/preview` from the synthetic policy fixtures, and the upload flow (`POST .../uploads` presigns, `POST .../files/{id}/confirm` is idempotent and answers `VALIDATION_FAILED` `file`/`MISSING` without the bytes, `GET .../files/{id}/download-url`). An unknown org is `NOT_FOUND`, an org that is not ready `ORG_NOT_PROVISIONED`, a KB `KB_NOT_FOUND`, and a rest starting with `orgs/` stands for core's 403 to 404 mapping. The demo org seeds a second KB and three files (ready, parsing, failed `INGEST_PARSE_FAILED`); each list call moves an in-progress file one step. Handlers are named `ragx...`.
- `fake-s3.ts` — a public fake of MinIO's `kb-raw` bucket outside `/api/v1`: `OPTIONS` and `POST /__mock/s3/kb-raw` (CORS for `MOCK_CORE_WEB_ORIGIN`, the policy's `content-length-range` is checked: `EntityTooLarge` / `EntityTooSmall` as XML) and `GET /__mock/s3/kb-raw/<key>` (the bytes as an attachment with `application/octet-stream`). Ticket and download URLs point at `MOCK_CORE_PUBLIC_URL` (default `http://localhost:<port>`).
- `POST /__mock/reset[?agent=name|?catalog=1]` — fake-core only (outside `/api/v1`, so the web app cannot reach it). `?catalog=1` restores only the providers, models and roles (the Settings e2e); the unscoped reset leaves them alone for the same parallel-spec reason. Unscoped, it restores every Agent (and every Agent's tool selection), conversation and run, the org fixtures, the KBs, files and stored objects. With `?agent=name` (the Agents e2e, per test) it restores only the seeded Agent of that name, because other specs run in parallel against the same fake.
- `fixtures/` — the synthetic refund-policy documents and citations, and the three synthetic Agent seeds.

## Dependencies

`agent-tool-sources.ts` serves Agent `GET/PUT .../tool-sources` for the Apps tab. It stores whole source selections per org/Agent, validates source ownership, counts active non-off App tools plus available KB tools, and enforces the named tool cap. Deleted Apps are filtered from selections on read.

- Uses: `ai` (stream helpers), `frontend/features/chat/{contract,scope}.ts`, `frontend/lib/core/types.ts` (core's generated types) and `frontend/lib/errors/codes.gen.ts`.
- Used by: `npm run dev:mock`, Playwright e2e in mock mode. Excluded from the Docker image.

## Run & test

```bash
npm run dev:mock            # fake core on :8787 + next dev with WEB_CORE_URL=http://localhost:8787
npm run mock-core           # fake core alone
```

Sign in with `owner@thomas.local` / `metro-wayfinding` (override with `MOCK_CORE_OWNER_EMAIL` / `MOCK_CORE_OWNER_PASSWORD`).
`MOCK_CORE_SPEED=0` makes scripted runs instant; `MOCK_CORE_PORT` moves the port (never 8080, which belongs to real core).

## Switching to real core

Nothing in `app/`, `features/` or `lib/` knows this module exists. Point `WEB_CORE_URL` at core
(`http://localhost:8080`, or `http://core:8080` in compose) and run `npm run dev`. The org-scoped Agents, conversations and
model-roles routes are real core routes; the synthetic chat script stays here for mock UI tests. Evidence previews
use the same core app proxy path and raw response shape as ragx.

## Conventions

Follow the root `AGENTS.md`. Every timing lives in `config.ts`; every scripted string in `fixtures/`.

## Common failures

- A Stop sent the instant the approval sign appears cancels a run that has not parked yet (the store keeps the sign and a `cancelled` run) → the mock parks the run when its stream closes, a few ms after the sign is drawn → e2e waits for `lastRun.status === "awaiting_approval"` first (`expectParked` in `e2e/helpers.ts`).

- `ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX` → strip-only mode rejects enums, namespaces and parameter properties → use plain fields and `as const` objects.
- Port 8787 in use → an older fake core is still running → stop it or set `MOCK_CORE_PORT`.

Synthetic KnowledgeBase responses include describeImages=false, matching the required ragx response snapshot.

Model-role assignment, clearing and org-role listing use SETTINGS_ROLES (chat.default, chat.fast, vision, decision); other role codes return VALIDATION_FAILED.

## FB-1b collections

FB-1b mock routes expose paged message, app tool/version, MCP/Composio tool and usage breakdown collections; metadata responses omit tool/version/usage arrays. The existing mock page helper also maps source-id pages while preserving full selection counts.

Agent source options and draft preview mirror the new core contract: independent kind/search/scope pages with meta.counts, stored selection semantics and a preview that does not save or enforce the cap. Source helpers expose metadata and eligible counts without per-server detail reads; the existing PUT still saves the whole set.

Source-option search uses the Agent source fold for case/accent-insensitive Vietnamese name/slug matches (đ/Đ → d), preserving literal substring semantics like core.

## Organization restore window (2026-11-14)

Organization fixtures include the generated lifecycle timestamps and restore-window seconds required by the core response schema.

- Members (RBAC C4): resend needs `members.create` and answers `MEMBER_ALREADY_EXISTS` for an active member; a member cannot patch or remove their own row or a holder of codes they lack (`FORBIDDEN`); the seed has an unexpired invitation with `emailStatus=not_configured` (`copy@example.com`) so the Copy login link path runs under `dev:mock`.

## Conversations follow the actor (RBAC C5)

`conversations.ts` scopes the one conversation list like core, by the mock actor's permissions (`?as=member` via `/__mock/as`; no `owner` parameter): the admin sees everything, a holder of `conversations.read` sees everything except the admin's, any other member only their own (a shorter list, never a refusal; the route label is `chat.use|conversations.read`). The admin's seeded conversations are hidden from a member, "Mock colleague" owns one seeded conversation (`c-dong-nghiep`) that a reader sees read-only, a chat saved by the handler is attributed to the acting user, and writing to someone else's conversation answers `CONVERSATION_NOT_FOUND`. Costs are not stripped for members in the mock.
