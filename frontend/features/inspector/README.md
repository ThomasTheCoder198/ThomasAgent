# features/inspector

## Purpose

The Run Inspector's record of one finished run (M4.2): every step with its time, tokens, cost and metadata drawn as a
waterfall, and a Phoenix link on each ragx tool call. Core builds the record (`backend-core/internal/inspector`);
this module reads it and draws it. It does not stream anything: while a run is live the chat's station table is the
view (`features/chat/evidence/RunInspector.tsx`), and it never builds a Phoenix URL itself.

## Entry points

- `api.ts` — `getInspection(orgId, runId, locale?)`: `GET /api/v1/orgs/{orgId}/runs/{runId}/inspector`. Another org's or
  user's run is a plain 404 `NOT_FOUND`. `contract.ts` has the path.
- `useInspection.ts` — `useInspection(orgId, runId, active)` returns `{ state, reload }`; state is
  `idle | loading | updating | ready | error`. Its initial read has neutral loading copy; after the chat stream settles,
  it polls a running core record
  three times with increasing delays; the panel and Inspector tab's active state cancels timers and ignores late reads.
- `InspectorWaterfall.tsx` — the summary (status, duration, cost, tokens, request id with a copy button, a reload
  button; for an approval chain, a "Continues run …" / "Continued by run …" link to the other run, M3a), a zero/middle/end time axis and one row per step. A row is a button: it shows the step's kind and name,
  duration and cost over a hairline track with proportional duration width on the run's own time scale; zero-duration
  steps use a tick and screen-reader label. It opens in place into
  `StepDetail`. Bars are thin marks coloured through `components/lines.ts` only (KB tools and the corrective rewrite green, the follow-up rewrite ink like other model work, other
  tools by the line of the part they join, model work ink); an error or skipped step also says so in words.
- `StepDetail.tsx` — by kind: router (route, confidence as a percent, "calibrated"), model (prompt sizes, tools
  offered), tool and rewrite (the query the model sent and, for a search, the selected chunks with file, section,
  page and score, from the message part with the same `toolCallId`; D5), the follow-up rewrite (6.2-2: `detail.kind` `followup`, shown as "Viết lại câu nối tiếp" with "Câu độc lập" or "Đã độc lập" from `detail.standalone`; the corrective one is "Viết lại khi không có kết quả"; `kindLabelKey` and `rewriteKindOf` in `step-view.ts`), the model call that wrote a flagged answer again (6.2-3: `detail.regenerate`, labelled "Viết lại câu trả lời" by `kindLabelKey` and `regenerateOf`), citation check, compaction, plus the error
  and core's `traceUrl` as "Mở trace trong Phoenix" (`target="_blank" rel="noreferrer"`).
- `EvalCandidateButton.tsx` + `evalCandidate.api.ts` (6.1-7) — "Thêm vào eval dataset" in the run summary, shown for a completed run when the org id is known. A popover with a label (Tốt / Chưa tốt / Cần xem, required) and an optional note; it posts only `{label, note}` to `POST …/runs/{runId}/eval-candidate` (core copies the turn from the stored conversation). 201 toasts "Đã thêm vào eval dataset", 200 "Đã có trong eval dataset"; a failure goes through the error toast (request id for 5xx). `apiFetchStatus` in `lib/api/client.ts` exposes the status.
- `step-view.ts` — pure logic: the run's time scale (`timelineOf`, `barOf`), cost views (`stepCostOf`, `runCostOf`),
  the typed readers of `detail` and of tool parts. `CostText.tsx` renders a cost; `InspectorSkeleton.tsx` is the
  loading state.

## Dependencies

- Uses: `lib/api` (client), `lib/core/types` (generated `RunInspection`, `InspectedStep`), `features/chat`
  (`run-view` stations, `KB_TOOL_NAMES`), `features/usage/cost-label` (`NO_FIGURE`), `lib/format`, shadcn `Button`,
  `Badge`, `Skeleton`.
- Used by: `features/chat/evidence/RunInspector.tsx` (the Inspector tab).

## Run & test

```bash
cd frontend
bun run test -- features/inspector features/chat/evidence
bunx playwright test e2e/inspector-jobs.spec.ts   # against `bun run dev:mock`
```

## Conventions

- **Cost (R3, D6).** A step with no ledger row shows "–"; a call nobody could price shows "chưa rõ chi phí", never
  $0.00; a step with priced and unpriced calls shows the priced part and says the rest is unknown. Step costs use
  `formatCostExact` (the ledger's six decimals, a priced zero included: "$0.000000", never a two-decimal "$0.00")
  because one cheap call is a fraction of a cent. Chunk scores use `formatScore` (two decimals, UI locale).
- **A run from before M4** has `detail: {}`, no ledger rows and no links: it renders with "–" and no link.
- **The rewritten query is not shown.** Core keeps no user text in `detail` (R7) and the message parts hold only the
  query the model sent and the retried search's chunks, so the rewrite step says the search ran again, that core
  does not keep the rewritten text, and that the Phoenix trace shows it only when ragx content tracing is on
  (`RAG_TRACE_CONTENT`, off by default; the dev stack turns it on in `deploy/ragx/.env`).
- Everything the join needs is in the thread: a step finds its part by `toolCallId`; without the part (older message)
  the step still shows its facts and link.

## Common failures

- No Phoenix link on a tool step → core has `CORE_PHOENIX_URL` unset, or ragx returned no valid trace id (core leaves
  `traceUrl` empty; the web never builds a link).
- The Inspector tab shows the station table with an error → the read failed (the request id is shown); Retry asks again.
- The tab says "Đang cập nhật chi tiết lượt chạy…" → core has not finished recording the run; the Inspector refreshes
  automatically a few times, and its reload button remains available after that bounded polling ends.

Router row names, titles and opened route details use the same translated label for kb, smalltalk, tool and out_of_scope. Unknown routes use a generic translated label; raw route codes are never displayed. RunInspector tests cover both locales.
