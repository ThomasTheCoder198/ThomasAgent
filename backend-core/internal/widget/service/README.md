# Widget service

`VisitorService` / `VisitorServiceImpl` / `NewVisitorService(VisitorServiceParams)` implements operator `List`, `Conversations`, `Transcript`, `Erase`. Page size is injected from conversation config. Cursors encode last-seen timestamp and visitor id; malformed cursors are field errors. Erase locks ownership, signals running runs via injected `VisitorRunStopper` (the existing chat control bus with deadline + finish timeout), clears ledger visitor attribution, deletes and audits in one transaction. A failed stop prevents deletion; a failed delete or audit rolls database changes back. The audit target is the widget, and only a SHA-256 prefix identifies the erased visitor.

## Purpose
Business rules and transactions of the operator widget registry.

## Entry points
- `WidgetService` / `WidgetServiceImpl` / `NewWidgetService(WidgetServiceParams)` (`widget_service.go`): `Get`, `Put`, `RotateKey`, `Delete`.
- Consumer-declared ports: `AgentReader`, `TxRunner`, `AuditWriter`. Audit names in `audit_events.go`.

## Dependencies
- Uses: `widget/repository`, `widget/model`, `agent/model`, `platform/audit`, `platform/config`, `platform/postgres`, `platform/tenant`
- Used by: `widget/controller`, `cmd/core`

## Run & test
```bash
cd backend-core
go test ./internal/widget/service -count=1
TESTCONTAINERS_RYUK_DISABLED=true go test ./tests/integration -run TestWidgetAPI -count=1 -p 1
```

## Conventions
The Agent check runs before the transaction; the widget row is locked `FOR UPDATE` in PUT, rotate and delete. The platform tenant and a missing tenant are refused. Audit metadata holds the agent id and changed field names only.

## Public side (M7 7.3-1)
- `FrameWidget` reuses the public enabled/current-key lookup and returns the stored allowlist for CSP even on a refused parent origin. It records the resolved widget id for the shared HTTP access log.
- `VisitorTokens` / `NewVisitorTokens(cfg, now, newJTI)` (`visitor_tokens.go`): `Issue` and `Verify` of the R6 token; every `Verify` failure is `VISITOR_TOKEN_INVALID` with the cause kept for the log.
- `PublicWidgetService` / `NewPublicWidgetService(PublicWidgetServiceParams)` (`public_widget_service.go`): `Config`, `CreateSession`, `Authenticate` (what `widget/middleware.VisitorAuth` calls), `SetIdentity`, `EraseSelf`. Consumer-declared ports: `PublicMetrics`, `VisitorSelfEraser` (`VisitorService.EraseSelf`, audit actor `visitor`), `ratelimit.Limiter`.
- The limiter fails closed (an error answers 429 with a full-window Retry-After) and is spent before the widget lookup. A resume runs in one transaction that locks the visitor row (`FOR UPDATE`), so it cannot interleave with an erase. The widget is found by key without a tenant; every later repository call runs in `tenant.WithID(ctx, widget.TenantID)`. Successful key lookups record the server-resolved widget id for boundary logs.


## FB-1b collections
Transcript previews use `ListLatest` with injected `HistoryLimit`; `TranscriptMessages` and `PublicMessages` check the conversation/visitor/widget mapping before the shared message keyset reader. Public index paging uses `(updated_at DESC,id DESC)` under the token visitor.

## Retention
`NewRetentionService` runs per-widget retention with an injected clock. It discovers widgets across tenants, then runs bounded conversation and orphan visitor batches in each widget tenant. Visitor row locks, ledger anonymization, and visitor deletion share a service transaction. Running conversations are kept. Errors are returned to the periodic boundary; successful runs log counts and duration.


Public message pages authorize tenant/widget/visitor/conversation before reading, then apply model.FilterMessages with the stored citation visibility. Public transcript results carry that visibility for the DTO projection.

## Public chat (M7 7.4-1)
`PublicChatService` / `NewPublicChatService(PublicChatParams)` (`public_chat_service.go`): `Begin`, `Follow`, `Stop` around the one `chat/service.ChatService` (consumer-declared `ChatRunner`). `Begin` puts the token's tenant and visitor in the context, re-reads the widget (by Agent) and the visitor so a rotated key, a disabled widget or an erased visitor ends the token at once (`VISITOR_TOKEN_INVALID`), answers `409 VISITOR_IDENTITY_REQUIRED` when the widget wants an identity the visitor has not given (before any limit is spent), then spends the R8 limits in order: per visitor per minute, per visitor per day, per IP per minute (`LimitMessage*` names are the `limit` metric label; the limiter fails closed; 429 carries `retryAfterSeconds`). The one running run per visitor (`409 VISITOR_RUN_IN_PROGRESS`) is checked inside `BeginRun`'s transaction under the visitor row lock. The body never names the widget, Agent, visitor, tenant or model. `spendLimit` is shared with the session limiter.

## Live filter and source preview (M7 7.4-2)
`PublicChatService.Begin` also returns the widget's `CitationVisibility` (read in `checkIdentity`) for the live stream filter. `VisitorService.PublicSourcePreview` answers `CONVERSATION_NOT_FOUND` for a conversation that is not the visitor's, `NOT_FOUND` for a snippet widget or a source the conversation never stored (`model.FindSource`), and otherwise calls `SourcePreviewer.FilePreview` with the KB and file of the stored locator (the client names neither). Source numbers restart per run, so the newest stored `S<n>` wins. `VisitorServiceParams.Previews` is `*ragx.Caller`; `ScanLimit` (`CORE_CONVERSATION_PAGE_MAX_LIMIT`) bounds the messages searched.

## Spend caps (M7 7.4-3, R14)
`WidgetBudget` / `NewWidgetBudget(WidgetBudgetParams)` (`widget_budget_service.go`): `Check(ctx, widget, visitorID)` runs inside `PublicChatService.Begin`, after identity and the rate limits and before the chat service. Order: platform and org (`CheckDaily`; its `BUDGET_DAILY_EXCEEDED` becomes `402 WIDGET_BUDGET_EXCEEDED` with the same `details.scope`), then the widget's `daily_usd`, then the visitor's `visitor_daily_usd`, each summed from `llm_usage` since 00:00 UTC (the budget service's day). A NULL cap costs no query. Details carry `scope` and `resetsAt` only, never a spend figure. Consumer-declared ports: `PlatformBudget`, `WidgetSpendReader`, `VisitorSpendReader`, `AlertGate` (`platform/oncegate`, Redis `SET NX`, TTL to end of day), `BudgetMetrics`.
Platform, org and widget blocks alert once per (widget, scope, UTC day): the gate key wins, then `core_widget_budget_blocked_total{scope}` increments and audit `widget.budget_exceeded` (actor `system`, target the widget, metadata `scope`, `day`) is written. A visitor block only increments the metric, every time. An unavailable gate or audit write is logged and the run is still refused.
