# inspector

The Inspector's "Thêm vào eval dataset" button is served by `internal/eval` (`eval-candidate` routes, plan 6.1-7); this package only reads runs.

## Purpose
The Run Inspector read: one run with every step it recorded, what each step's model calls cost, and a Phoenix link for
each ragx tool call (M4.2). It only reads; it does not write steps or ledger rows (the run loop does) and it serves no
message text: tool inputs, outputs and answers stay in `messages.parts`, which the browser joins to a step by
`toolCallId` (R7).

## Entry points
- `controller/inspector_controller.go`: `HandleInspectRun` serves `GET /api/v1/orgs/:orgId/runs/:runId/inspector`
  (`controller.RoutePath`), mounted by `cmd/core/routes.go` behind `RequireSession` and `RequireOrg`. It maps the path
  run id and the session user to the service and writes the DTO.
- `service/inspector_service.go`: `InspectorService.Inspect(ctx, runID, userID)` returns a `model.Inspection`.
- `dto/inspection.go`: `RunInspection`, `InspectedRun` and `InspectedStep`, the camelCase wire shape (contract
  `RunInspection` in `contracts/openapi/core.v1.yaml`).
- `model/inspection.go`: `Inspection`, `InspectedStep` and the cost source constants.

## Dependencies
- Uses: `conversation` repos (`RunRepo.GetRun`, `RunRepo.ListSteps`, `ConversationRepo.GetConversation`), `usage`
  (`UsageRepo.ListByRun`), `platform/outbound` (`IsRagxTraceID`), `platform/postgres`, named errors.
- Config: `CORE_PHOENIX_URL` (empty = no links).
- Used by: `cmd/core` (wiring), the web Run Inspector (4.2-5).

## Run & test
```bash
cd backend-core
go test ./internal/inspector/... -count=1
go test ./tests/integration -run 'TestInspector' -p 1 -count=1
```
The integration tests start Postgres with testcontainers; on the Windows host set `DOCKER_HOST`,
`TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE` and `TESTCONTAINERS_RYUK_DISABLED=true` first.

## Conventions
- **Tenancy (rule 11).** The run is read through the tenant in ctx (the org middleware), then its conversation through
  tenant and session user, and `conversation.UserID` must equal the `userID` argument, unless the principal holds `conversations.read` (then any
  conversation but the platform admin's, see "Other users' runs" below). Another org's run, an unreadable user's run, an unknown id and a malformed id are all `NOT_FOUND` (404, never 403), whatever `orgId` the path names.
  Only the hidden codes (`RUN_NOT_ACTIVE`, `CONVERSATION_NOT_FOUND`) become `NOT_FOUND`; a database outage stays a 5xx.
- **Cost join (R13).** Ledger rows join to steps by `(run_id, step)`. `Calls` is the rows on the step, `Attempts` the
  sum of their `attempts`, `CostUSD` the sum of the priced rows rounded to the column's six decimals, and `nil` when no
  row is priced (never 0). `CostSource` is the rows' common source (`provider`, `price_table`, `unknown`), `mixed`
  when they differ (an unpriced row beside a priced one counts), and `""` with no row. `UnpricedCalls` counts every
  unpriced row of the run, including one whose step row was never recorded (a lost lease).
- **Trace link (R8).** `TraceURL = CORE_PHOENIX_URL + "/redirects/traces/" + detail.ragxTraceId`, built only when the
  config is non-empty and the id passes `outbound.IsRagxTraceID` (32 lowercase hex); trailing slashes of the base are
  dropped. Anything else gives `""`.
- **Detail** is passed through as stored (`{}` for a step from before M4); the service never adds user or document text.
- **Logs and metrics** come from the HTTP middleware; the service logs nothing itself (rule 6, one log per boundary).

## Common failures
- A step shows cost "–" although the model was called → no `llm_usage` row on that step number (pre-M4 run, a ledger
  failure, or the call belongs to an org's own key, D6) → check `llm_usage` for the run.
- `traceUrl` is empty on a tool step → `CORE_PHOENIX_URL` is unset, or the ragx response carried no valid
  `X-Ragx-Trace-Id`, so `detail` has no `ragxTraceId`.
- 404 for a run you know exists → it belongs to another org or user, or the path's org is not the run's org.

## Approval chains (M3a)
The run in the response carries `resumedFromRunId` (the parked run this one continues) and `resumedByRunId` (the run that continued it), both null outside a chain, so the parked run's router step, first model step and auto tools stay reachable from the continuation that overwrote the message's run metadata. `lastRun.costUsd` stays the latest run's own cost; the chain total is the sum over the links.

## Other users' runs (RBAC B5)

`Inspect` reads the run's conversation with `GetReadable(includeOthers)`, where `includeOthers` is `conversations.read` held by the principal (`Deps`: `PrincipalReader`, nil means own runs only). A holder sees runs of other people's conversations, but never the platform admin's: those are `NOT_FOUND`, like an unknown run. 

## Money (RBAC B6, plan D12)
Without `usage.read` (a principal that lacks it; no principal keeps the amounts) `Inspect` clears every amount: `Inspection.CostHidden` is set, `run.costUsd` and each step's `costUsd` are dropped (the keys are absent, via `costmask.Cost` with `omitzero`), `costSource` is `""` and `unpricedCalls` is 0. Tokens, durations, steps and `modelRef` stay. The admin and a holder of `usage.read` get today's shape, with `null` for an unpriced run.
