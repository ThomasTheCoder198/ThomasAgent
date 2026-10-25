# Integration tests

## Purpose
HTTP tests that cross layers and domains: real login, session, CSRF, rate limiting, event streams, the provider API organization provisioning and the app proxy.

## Entry points
- `auth_*_test.go`: auth flows
- `llmprovider_*_test.go`: provider routes with a real login
- `org_roles_test.go`: per-org model roles (org row → platform row → decision→chat.fast), the org role routes, and clearing a platform role
- `model_capabilities_test.go`: `PATCH /api/v1/models/{modelId}`: an edit survives sync, input validation, and the guard on roles still pinned to the model
- `appproxy_http_test.go`: the generic ragx app proxy (scope, paths, headers, error table, session and CSRF) against the same fake
- `run_steps_detail_test.go`: the run step detail migration down/up on a throwaway testcontainer, metadata round trip, legacy `{}` default and tenant-scoped listing. Migration tests (`usage_ledger_test.go`, `chat_migration_test.go`, this one) roll back with `postgres.MigrateDownTo` by migration filename, never with a bare `Down` that assumes their migration is the newest.
- `chat_repository_test.go`: agent, conversation, message and run repositories against Postgres, including tenant scope, cross-tenant parent inserts (repository and composite foreign keys) and the `ListRange` bounds; `chat_migration_test.go` runs the agents/chat migration down and up again on a throwaway container; `chat_fixture_test.go` holds the shared seed helpers (`seedReadyOrg`, `seedUser`, `orgContext`, `conversationContext`)
- `chat_store_test.go`: the `ChatStore` lifecycle (conversation, messages, runs and steps, history with `PeakInputTokens`, `ListMessagesRange`, summary, regenerate drop), stale-run expiry, `BeginRun`/`FinishRun` row-lock contention with the deadline set after lock-wait observation, atomic first-conversation creation with tenant and user scope, concurrent Agent mismatch and same-org user ownership; `conversation_http_test.go`: the Conversations API (paging, get with scope, rename, delete and same-org user isolation); `tenant_isolation_test.go`: org B cannot list, read, change or claim org A's agents, conversations and runs (over HTTP and through every `ChatStore` writer), and the org-role, agent and conversation routes run only behind the real `RequireOrg`
- `run_lease_test.go`: the run lease (one claimer wins, held, expired, queued past deadline, fenced `RecordStep`/`FinishRun`/`RenewLease`, expiry racing each writer, `FailRun` flipping once); `chat_worker_test.go`: the `chat.runs` handler with a fake executor (events and terminal event, Stop before subscribe and between steps, heartbeat failure, stream caps, duplicate delivery, interrupted run never re-run, trace parent); `run_stream_test.go`: the relay with the database fallback (`Follow` + `RelayEnd`); `chat_request_id_test.go`: one `BeginRun` request id found in the outbox row, the stream entry, the worker logs and every run event; `chat_run_fixture_test.go`: `BeginRun`/claim helpers
- `steer_test.go`: the steer route over the same fixture (`TestSteer_*`): a running run queues the trimmed text (list `steer:{runId}` with a TTL, `chat steer requested` log), the sixth text is `STEER_QUEUE_FULL`, bad input is refused before anything is queued, a finished, missing, another org's and another user's run all answer the same `RUN_NOT_ACTIVE` and queue nothing, a push made before the worker claims reaches the first step, and a real run inside `kb_search` takes a steer into its next model step (stream shows `data-steer`, the provider's second request ends with it, the stored answer keeps it, the worker logs `chat steer applied`); one Redis subscriber per run carries Stop and Steer
- `chat_http_test.go` + `chat_http_fixture_test.go`: the whole chat route (`ChatService`, relay, stop bus) over the real worker handler and run loop, Postgres, Redis, a scripted provider and the fake ragx; only the session/org middleware is a header-driven stub. Covers the stream to `[DONE]` and what it stores, one request id from the browser to ragx and the run row, a new conversation, rollback of a new conversation on a forced `BeginRun` failure while an existing one remains, Stop by disconnect and by the stop endpoint (scoped to user and org, idempotent), a second send, the run deadline, an `error` part with `requestId`, a worker that never answers (`RUN_INTERRUPTED`), regenerate on an answer and on a user message, an exact catalog code for a rejected model before any row exists, the requested model and locale on the run, log hygiene and bad bodies
- `chat_run_loop_test.go`: the real run loop in the real worker handler with the real ragx caller against the fake ragx and a scripted provider: one tool call, an answer with a source, the request id at ragx (`X-Request-Id`, token `rid`) and never at the provider, scope only from the Agent; `ragx_tools_test.go`: `CallTool` against the same fake ragx (the tool token, `X-Request-Id`); `organization_http_test.go`: organization routes against a fake ragx; `ragx_fake_test.go` is that fake (it verifies every App token with the shared vector key from `contracts/app-token.json`, like ragx, and is reused by the proxy tests)
- `chat_ledger_test.go`: the cost ledger on the real run loop (`TestRun_*`): the `llm_usage` row of a model call survives a lease lost just before `FinishRun` (which then never writes `runs.cost_usd`), and a finished run's `runs.cost_usd` equals the sum of its ledger rows and joins each row to its `run_steps` step.
- `chat_budget_test.go`: the budget guard on the real chat route (`TestBudget_*`): two sends at spend 0 both start (the daily check is not a reservation), and once their ledgered spend (3.0 each, cap 5) has landed the third gets 402 `BUDGET_DAILY_EXCEEDED` as plain JSON with no SSE headers, no run, outbox row, conversation or message. `chatHTTPOptions.runDeps` lets a test give the run loop a real ledger and budget.
- `budget_api_test.go`: the budget routes behind the real session and CSRF middleware (`TestBudgetAPI_*`): seed, PUT, raise-today and GET against the real tables and spend, the stored rows, one audit event per write with old and new values, 401 without a session, and two concurrency cases (competing raises; a limits update racing a raise) that only pass with the budget write lock; they add a test-only trigger with `pg_sleep` on their own container to widen the race.
- `usage_api_test.go`: the Usage summary behind the real session middleware (`TestUsageAPI_*`), covering cross-tenant day/model/role totals, unknown costs, P95 duration, tool errors, optional `orgId` filtering, and 401 without a session.

## Dependencies
- Uses: every domain, Docker Postgres and Redis
- Used by: CI (`task test:core`)

## Run & test
```bash
cd backend-core
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -count=1
```

## Conventions
Unit tests belong next to their code; only tests that need several layers wired together go here.
